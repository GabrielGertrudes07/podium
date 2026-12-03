package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
	"github.com/GabrielGertrudes07/podium/daemon/internal/search"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// custoIntervalo é de quanto em quanto tempo o coletor relê as transcrições com sessão rodando; sem nenhuma, custoIntervaloOcioso
// (plano 244: o custo novo só nasce de sessão viva, então ocioso basta olhar de vez em quando).
const (
	custoIntervalo       = 60 * time.Second
	custoIntervaloOcioso = 5 * time.Minute
)

// intervaloCusto escolhe o intervalo da próxima passada.
func intervaloCusto(sessoesVivas int) time.Duration {
	if sessoesVivas > 0 {
		return custoIntervalo
	}
	return custoIntervaloOcioso
}

// custo liga o plano 06 ao daemon: mesmo mesa.db (conexão própria, WAL, busy_timeout), rotas
// /v1/cost/*, vínculo sessão ↔ transcrição e coletor periódico.
type custo struct {
	cs        *cost.Store
	svc       *cost.Service
	importing atomic.Bool         // true enquanto o coletor lê transcrições (campo "importing" do resumo)
	ix        *search.Indexador   // plano 147: índice do texto das conversas, alimentado a cada passada do coletor; nil = desligado
	passou    bool                // plano 244: já fez a primeira passada (só a rodada do coletor mexe)
	vistos    map[string]arqVisto // plano 243: tamanho e mtime da transcrição já indexada por sessão não ativa (só a goroutine do coletor mexe)
	prices    *cost.Prices        // tabela única de preços e catálogo de modelos (plano 59A); nil se o arquivo de override está inválido
}

// arqVisto identifica o estado de uma transcrição na última indexação bem-sucedida.
type arqVisto struct {
	path string
	size int64
	mod  time.Time
}

func abrirCusto(dir string, st *store.Store) (*custo, error) {
	cs, err := cost.Open(filepath.Join(dir, "mesa.db"))
	if err != nil {
		return nil, err
	}
	if err := cs.Migrate(); err != nil {
		cs.Close()
		return nil, err
	}
	svc := &cost.Service{Store: cs, Exists: func(ctx context.Context, id string) (bool, error) {
		_, err := st.GetSession(ctx, id)
		if err == store.ErrNotFound {
			return false, nil
		}
		return err == nil, err
	}}
	c := &custo{cs: cs, svc: svc}
	c.prices, err = cost.LoadPrices(os.Getenv("PODIUM_PRICES"))
	svc.Prices = c.prices
	if err != nil {
		log.Printf("podiumd: custo: preços: %v (coletor e lista de modelos desligados)", err)
	}
	svc.Importing = c.importing.Load
	return c, nil
}

func (c *custo) Close() { _ = c.cs.Close() }

// Mount registra as rotas do custo (o token vem do mux de quem chama).
func (c *custo) Mount(mux *http.ServeMux) {
	cost.RegisterRoutes(mux, c.svc)
	if c.prices != nil {
		cost.RegisterModelRoutes(mux, c.prices) // GET /v1/models: a lista de modelos vem só daqui (plano 59A)
	}
}

// Link é o gancho OnLink do Manager.
func (c *custo) Link(x store.Session) {
	parent := ""
	if x.ParentID != nil {
		parent = *x.ParentID
	}
	if err := c.cs.LinkSession(x.AgentSessionID, x.ID, parent, x.Account, x.Title); err != nil {
		log.Printf("podiumd: custo: vínculo da sessão %s: %v", x.ID, err)
		return
	}
	if err := c.cs.RecordTitle(x.AgentSessionID, x.Title, time.Now()); err != nil {
		log.Printf("podiumd: custo: título da sessão %s: %v", x.ID, err)
	}
}

// Passada lê as transcrições uma vez e atualiza custo/contexto das sessões tocadas.
func (c *custo) Passada(ctx context.Context, col *cost.Collector, mgr *session.Manager) {
	// Warm só quando a passada importou algo (ou na primeira): a rota recalcula sozinha quando o cache vence.
	primeira := !c.passou
	c.passou = true
	c.importing.Store(true)
	res, err := col.Run()
	c.importing.Store(false)
	if err != nil {
		log.Printf("podiumd: custo: coletor: %v", err)
		return
	}
	if primeira || res.Files > 0 || res.Added > 0 {
		c.svc.Warm(30) // deixa o resumo da tela pronto em segundo plano
	}
	for _, ref := range res.Touched {
		d, ok, err := c.svc.UpdateEvent(ctx, ref)
		if err != nil || !ok {
			if err != nil {
				log.Printf("podiumd: custo: evento %s: %v", ref, err)
			}
			continue
		}
		_, tokens, err := c.svc.SessionStats(ctx, d.SessionID)
		if err != nil {
			log.Printf("podiumd: custo: contexto %s: %v", d.SessionID, err)
			continue
		}
		if err := mgr.ApplyCost(ctx, d, tokens); err != nil {
			log.Printf("podiumd: custo: gravar %s: %v", d.SessionID, err)
		}
	}
}

// indexarOrcamento limita quanto cada passada gasta indexando (o backlog do primeiro uso se espalha por várias passadas).
const indexarOrcamento = 20 * time.Second

// Indexar alimenta o índice de conteúdo (plano 147) com o que cresceu nos jsonl desde a última passada. Falha de uma sessão não
// para as demais; o que ficou para trás entra na passada seguinte (o cursor guarda o ponto).
func (c *custo) Indexar(ctx context.Context) {
	if c.ix == nil {
		return
	}
	todas, err := c.ix.Store.ListSessions(ctx)
	if err != nil {
		log.Printf("podiumd: busca: listar sessões: %v", err)
		return
	}
	limite := time.Now().Add(indexarOrcamento)
	for _, x := range todas {
		if ctx.Err() != nil || time.Now().After(limite) {
			return
		}
		var atual arqVisto
		if x.Status != api.StatusAtiva && c.ix.Transcript != nil {
			// Sessão parada cuja transcrição não mudou desde a última passada: não abre nem lê nada.
			if p := c.ix.Transcript(x); p != "" {
				if fi, err := os.Stat(p); err == nil {
					atual = arqVisto{p, fi.Size(), fi.ModTime()}
					if v, ok := c.vistos[x.ID]; ok && v == atual {
						continue
					}
				}
			}
		}
		if err := c.ix.Indexar(ctx, x, x.Status != api.StatusAtiva); err != nil {
			log.Printf("podiumd: busca: indexar %s: %v", x.ID, err)
		} else if atual.path != "" {
			if c.vistos == nil {
				c.vistos = map[string]arqVisto{}
			}
			c.vistos[x.ID] = atual
		}
	}
}

// Rodar faz uma passada agora e depois a cada custoIntervalo, até ctx acabar. As pastas de transcrição vêm das contas
// cadastradas (lidas a cada passada: conta nova vale sem reiniciar) mais os padrões ~/.claude e ~/.codex.
func (c *custo) Rodar(ctx context.Context, mgr *session.Manager, contas *accounts.Service) {
	prices := c.prices
	if prices == nil {
		return // o erro já foi registrado em abrirCusto
	}
	home, _ := os.UserHomeDir()
	col := &cost.Collector{Store: c.cs, Prices: prices, RootsFn: func() ([]string, []string) {
		cl, cx := contas.Roots()
		return cost.Roots(home, cl, cx)
	}, AccountRootsFn: contas.RootsByAccount} // plano 66: de qual conta é cada transcrição
	for {
		c.Passada(ctx, col, mgr)
		c.Indexar(ctx)
		t := time.NewTimer(intervaloCusto(mgr.LiveCount()))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
