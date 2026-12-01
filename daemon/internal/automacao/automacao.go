// Package automacao é o motor único das ações automáticas do daemon (plano 91.1): cada tipo tem uma preferência (perguntar, sempre ou
// nunca; padrão perguntar); na primeira vez de um tipo o dono é perguntado por um item de fila; toda ação feita deixa registrado o
// porquê (session_event, evento WS e linha no COORDENACAO.md do esforço), escrito pelo próprio daemon, nunca pelo agente.
package automacao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Tipos são as ações automáticas conhecidas, na ordem em que a API as devolve.
var Tipos = []string{api.AutoEncerrarConcluida, api.AutoRotacionar, api.AutoAbrirPlanos, api.AutoIntegradora, api.AutoTrocarOrquestradora, api.AutoContinuarSessao, api.AutoTrocarConta, api.AutoRevisarPR, api.AutoReiniciarOcioso, api.AutoMergearLote, api.AutoViaRapida}

var rotulos = map[string]string{
	api.AutoEncerrarConcluida:   "Encerrar a sessão quando o trabalho dela terminar",
	api.AutoRotacionar:          "Rotacionar a sessão quando o contexto encher",
	api.AutoAbrirPlanos:         "Abrir as executoras dos planos aprovados",
	api.AutoIntegradora:         "Abrir a integradora quando as executoras terminarem",
	api.AutoTrocarOrquestradora: "Trocar a orquestradora quando o contexto dela encher",
	api.AutoContinuarSessao:     "Mandar \"continue\" à sessão parada no meio do trabalho",
	api.AutoTrocarConta:         "Trocar a sessão de conta quando a cota da conta acabar",
	api.AutoRevisarPR:           "Revisar o diff do PR que a executora reporta (Sonnet, teto curto)",
	api.AutoMergearLote:         "Mergear o lote de PRs depois do preflight completo",
	api.AutoViaRapida:           "Via rápida para mudança pequena de app (PR só de app/src, sem integradora)",
	api.AutoReiniciarOcioso:     "Reiniciar o daemon quando houver versão nova e nenhuma sessão estiver em turno",
}

// PreviewPergunta é fixo: o daemon descreve o efeito de aprovar; o porquê do pedido é só contexto.
const PreviewPergunta = "Primeira vez deste tipo de ação automática. Aprovar faz a ação agora e passa a fazê-la sozinho daqui em diante (grava “sempre”); recusar não faz e grava “nunca”. Você muda isso depois em Ajustes."

// MaxPorque limita o texto do porquê que vai ao registro e ao item de fila.
const MaxPorque = 500

// Decisao é a resposta de Decidir.
type Decisao string

const (
	Executar  Decisao = "executar"  // preferência sempre: faça a ação e depois chame Registrar
	Perguntar Decisao = "perguntar" // o dono foi (ou já estava sendo) perguntado: não faça agora
	Nao       Decisao = "nao"       // preferência nunca: não faça e não pergunte
)

// InvalidError é um tipo, valor ou pedido inválido (a rota responde 400).
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Pedido descreve uma ação automática que o daemon quer fazer.
type Pedido struct {
	Tipo string
	// Sessao é a sessão VIVA onde o item de fila aparece e a que o registro pertence.
	Sessao string
	// Alvo é o que a ação afeta (id de sessão, nome de esforço…). Com Tipo e Sessao é a chave de não duplicar o pedido ao dono.
	Alvo string
	// Esforco é o esforço cujo COORDENACAO.md recebe o porquê ("" = só session_event e evento WS).
	Esforco string
	Porque  string
	// Unica (plano 91.3, item O): pergunta avulsa ao dono, sem preferência. Decidir sempre pergunta (ignora sempre/nunca); aprovar
	// executa só esta vez e recusar não grava nada. Preview, se informado, substitui o texto padrão do item de fila.
	Unica   bool
	Preview string
}

// Prefs é onde as preferências ficam (store.Store: tabela meta, sem migration).
type Prefs interface {
	GetMeta(ctx context.Context, key string) (string, error)
	SetMeta(ctx context.Context, key, value string) error
}

// Fila é a parte da fila "Precisa de você" que o motor usa.
type Fila interface {
	Enqueue(ctx context.Context, sessionID string, r queue.Request) (api.QueueItem, bool, error)
}

// Options liga o motor ao resto do daemon.
type Options struct {
	Prefs Prefs
	// Evento grava um session_event (store.AddEvent).
	Evento func(ctx context.Context, sessionID, typ, data, at string) error
	// Publish entrega eventos ao stream (/v1/events). Pode ser nil.
	Publish func(typ string, data any)
	// Pasta devolve a pasta do esforço onde fica o COORDENACAO.md (ciclo.PastaDoEsforco com a pasta da sessão). Pode ser nil.
	Pasta func(ctx context.Context, sessionID, esforco string) (string, error)
	Now   func() time.Time
}

// Service é o motor.
type Service struct {
	opt Options

	mu        sync.Mutex
	fila      Fila
	executor  map[string]func(context.Context, Pedido) error
	pendentes map[string]Pedido // id do item de fila → ação que espera o dono
	wg        sync.WaitGroup
}

// New cria o motor. A fila entra depois (SetFila): ela mesma precisa do OnDecided deste serviço.
func New(opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{opt: opt, executor: map[string]func(context.Context, Pedido) error{}, pendentes: map[string]Pedido{}}
}

// SetFila liga a fila. Sem ela, Decidir em perguntar devolve erro.
func (s *Service) SetFila(f Fila) {
	s.mu.Lock()
	s.fila = f
	s.mu.Unlock()
}

// Executor registra o que fazer quando o dono aprova um pedido do tipo. Roda no máximo uma vez por item aprovado.
func (s *Service) Executor(tipo string, fn func(context.Context, Pedido) error) {
	s.mu.Lock()
	s.executor[tipo] = fn
	s.mu.Unlock()
}

// Esperar bloqueia até as execuções disparadas por OnDecided terminarem (testes e desligamento).
func (s *Service) Esperar() { s.wg.Wait() }

func chave(tipo string) string { return "automacao:" + tipo }

// TipoValido diz se o tipo é um dos conhecidos.
func TipoValido(t string) bool {
	for _, x := range Tipos {
		if x == t {
			return true
		}
	}
	return false
}

// valorValido: dreno só existe para reiniciar_ocioso (plano 75).
func valorValido(tipo, v string) bool {
	if v == api.AutoDreno {
		return tipo == api.AutoReiniciarOcioso
	}
	return v == api.AutoPerguntar || v == api.AutoSempre || v == api.AutoNunca
}

// Pref devolve a preferência do tipo (padrão perguntar). Valor gravado inválido também vale como perguntar.
func (s *Service) Pref(ctx context.Context, tipo string) (string, error) {
	if !TipoValido(tipo) {
		return "", &InvalidError{"tipo de automação desconhecido: " + tipo}
	}
	v, err := s.opt.Prefs.GetMeta(ctx, chave(tipo))
	if errors.Is(err, store.ErrNotFound) {
		return padraoDe(tipo), nil
	}
	if err != nil {
		return "", err
	}
	if !valorValido(tipo, v) {
		return padraoDe(tipo), nil
	}
	return v, nil
}

// padraoDe é a preferência sem registro: perguntar, salvo a revisão automática do PR, que o dono deixou ligada por padrão (plano 112),
// e a via rápida de app (plano 78), ligada por padrão (só "nunca" a desliga; o merge dela segue a preferência mergear_lote).
func padraoDe(tipo string) string {
	if tipo == api.AutoRevisarPR || tipo == api.AutoViaRapida {
		return api.AutoSempre
	}
	return api.AutoPerguntar
}

// Todas devolve a preferência de cada tipo.
func (s *Service) Todas(ctx context.Context) (map[string]string, error) {
	out := make(map[string]string, len(Tipos))
	for _, t := range Tipos {
		v, err := s.Pref(ctx, t)
		if err != nil {
			return nil, err
		}
		out[t] = v
	}
	return out, nil
}

// Definir grava as preferências citadas. Tudo é validado antes: um tipo ou valor inválido não muda nada.
func (s *Service) Definir(ctx context.Context, novas map[string]string) error {
	if len(novas) == 0 {
		return &InvalidError{`corpo inválido: esperado {"preferencias": {"<tipo>": "perguntar"|"sempre"|"nunca"}}`}
	}
	for t, v := range novas {
		if !TipoValido(t) {
			return &InvalidError{"tipo de automação desconhecido: " + t}
		}
		if !valorValido(t, v) {
			return &InvalidError{fmt.Sprintf("valor inválido para %s: %q (use perguntar, sempre ou nunca; dreno só em reiniciar_ocioso)", t, v)}
		}
	}
	for t, v := range novas {
		if err := s.opt.Prefs.SetMeta(ctx, chave(t), v); err != nil {
			return err
		}
	}
	return nil
}

func limitar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= MaxPorque {
		return s
	}
	s = s[:MaxPorque]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Decidir responde se o daemon pode fazer a ação agora. sempre → Executar (quem chama faz e então chama Registrar); nunca → Nao;
// perguntar → cria o item de fila `automacao` (que sai pelo push de sempre) e devolve Perguntar sem executar. O mesmo tipo e alvo
// ainda esperando o dono na mesma sessão não duplica. Quando o dono aprova, o Executor do tipo roda uma vez (OnDecided).
func (s *Service) Decidir(ctx context.Context, p Pedido) (Decisao, error) {
	if !TipoValido(p.Tipo) {
		return "", &InvalidError{"tipo de automação desconhecido: " + p.Tipo}
	}
	if !p.Unica {
		pref, err := s.Pref(ctx, p.Tipo)
		if err != nil {
			return "", err
		}
		switch pref {
		case api.AutoSempre:
			return Executar, nil
		case api.AutoNunca:
			return Nao, nil
		}
	}
	p.Porque = limitar(p.Porque)
	if p.Sessao == "" || p.Porque == "" {
		return "", &InvalidError{"pedido de automação sem sessão ou sem porquê"}
	}
	s.mu.Lock()
	fila := s.fila
	s.mu.Unlock()
	if fila == nil {
		return "", errors.New("a fila do dono não está ligada ao motor de automações")
	}
	// A ordem dos travamentos é sempre fila → motor (OnDecided e OnCreated rodam com a fila presa): nunca seguro s.mu ao chamar a fila.
	preview := PreviewPergunta
	if p.Unica && p.Preview != "" {
		preview = p.Preview
	}
	_, _, err := fila.Enqueue(ctx, p.Sessao, queue.Request{Kind: api.QueueAutomacao, Risk: api.RiscoBaixo, Preview: preview,
		Command: rotulos[p.Tipo] + ": " + p.Porque, Key: chave(p.Tipo) + ":" + p.Alvo,
		OnCreated: func(it api.QueueItem) {
			s.mu.Lock()
			s.pendentes[it.ID] = p
			s.mu.Unlock()
		}})
	if err != nil {
		return "", err
	}
	return Perguntar, nil
}

// OnDecided é o gancho da fila (queue.Options.OnDecided), chamado com a fila presa: não bloqueia. Só decisão do dono vale (expirar,
// cancelar e sessão encerrada não gravam preferência nem executam). Aprovado: grava sempre e executa a ação pendente uma única vez
// (o pedido sai do mapa na primeira decisão, então repetir não executa de novo). Negado: grava nunca.
func (s *Service) OnDecided(it api.QueueItem) {
	if it.Kind != api.QueueAutomacao || it.DecidedBy != queue.ByDono {
		return
	}
	s.mu.Lock()
	p, ok := s.pendentes[it.ID]
	delete(s.pendentes, it.ID)
	fn := s.executor[p.Tipo]
	s.mu.Unlock()
	if !ok {
		return
	}
	ctx := context.Background()
	valor := api.AutoNunca
	if it.Status == api.QueueAprovado {
		valor = api.AutoSempre
	}
	if !p.Unica { // pergunta avulsa (item O) não mexe na preferência do tipo
		if err := s.opt.Prefs.SetMeta(ctx, chave(p.Tipo), valor); err != nil {
			log.Printf("podiumd: automação %s: não consegui gravar a preferência %s: %v", p.Tipo, valor, err)
		}
	}
	if it.Status != api.QueueAprovado {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if fn == nil {
			s.falhou(ctx, p, errors.New("nenhuma ação registrada para este tipo"))
			return
		}
		if err := fn(ctx, p); err != nil {
			s.falhou(ctx, p, err)
			return
		}
		if err := s.Registrar(ctx, p.Sessao, p.Esforco, p.Tipo, p.Porque); err != nil {
			log.Printf("podiumd: automação %s feita, mas o registro falhou: %v", p.Tipo, err)
		}
	}()
}

func (s *Service) falhou(ctx context.Context, p Pedido, err error) {
	log.Printf("podiumd: o dono aprovou a automação %s mas a ação falhou: %v", p.Tipo, err)
	data, _ := json.Marshal(map[string]string{"tipo": p.Tipo, "error": err.Error()})
	_ = s.opt.Evento(ctx, p.Sessao, "automation_failed", string(data), store.Now())
}

// Registrar deixa o porquê de uma ação automática já feita: session_event `automation` na sessão, evento WS automation.done e uma
// linha datada no COORDENACAO.md da pasta do esforço (esforco vazio ou sem pasta: só os dois primeiros). Escrito pelo daemon.
func (s *Service) Registrar(ctx context.Context, sessao, esforco, tipo, porque string) error {
	if !TipoValido(tipo) {
		return &InvalidError{"tipo de automação desconhecido: " + tipo}
	}
	porque = limitar(porque)
	if sessao == "" || porque == "" {
		return &InvalidError{"registro de automação sem sessão ou sem porquê"}
	}
	var errs []error
	data, _ := json.Marshal(api.AutomationDoneData{SessionID: sessao, Esforco: esforco, Tipo: tipo, Porque: porque})
	if err := s.opt.Evento(ctx, sessao, "automation", string(data), store.Now()); err != nil {
		errs = append(errs, err)
	}
	if s.opt.Publish != nil {
		s.opt.Publish(api.EventAutomationDone, api.AutomationDoneData{SessionID: sessao, Esforco: esforco, Tipo: tipo, Porque: porque})
	}
	if esforco != "" && s.opt.Pasta != nil {
		dir, err := s.opt.Pasta(ctx, sessao, esforco)
		if err == nil {
			if tipo == api.AutoRevisarPR { // plano 67: a revisão publicada vai na linha de formato fixo
				_, err = ciclo.RegistrarCoordenacao(dir, ciclo.EvRevisaoPublicada, "-", porque, s.opt.Now())
			} else {
				_, _, err = ciclo.Coordenar(dir, fmt.Sprintf("automação %s (sessão %s): %s", tipo, sessao, porque), s.opt.Now())
			}
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
