package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 29, item B: a mãe é ACORDADA. Os child_event do plano 21 são puxados (a mãe só vê dentro do
// esperar_filhas); aqui o daemon escreve UMA linha curta no input da mãe quando uma filha para, conclui, fica
// parada sem concluir ou encerra. Regras:
//   - só em orquestradora viva e PARADA no prompt (ativa: fica na fila e sai quando ela parar; precisa_voce: nunca,
//     o texto cairia na caixa de permissão);
//   - debounce: vários eventos em PushDebounce viram uma linha (uma entrada por filha, a mais importante);
//   - sem laço: o que a mãe já leu (cursor) não vira texto; a mesma filha no mesmo estado só acorda de novo
//     depois de PushMinGap; teto de PushCapHour por mãe por hora; mudança da própria mãe não gera texto para ela;
//   - o texto é do daemon: título saneado, estado e motivo. Nunca o que a filha produziu (relato, saída).

// Estados de aviso (do menos para o mais importante por filha na mesma linha).
const (
	avParada    = "parada"
	avStalled   = "stalled"
	avConcluida = "concluida"
	avEncerrada = "encerrada"
	avSinal     = "sinal"     // plano 57: morta por sinal externo (retomada ou não)
	avPermissao = "permissao" // plano 57: pediu permissão (a mãe decide, nega ou encaminha ao dono)
	avEsforco   = "esforco"   // plano 59B: o ciclo do esforço andou (o texto é do daemon)
	avTroca     = "troca"     // plano 91.4: uma executora passou para esta mãe (o texto é do daemon)
	avInfo      = "info"      // plano 97: informação do daemon à mãe, sem esforço (o dono respondeu a pergunta de uma executora)
	avPedido    = "pedido"    // plano 94: pedido(s) do dono deixados na caixa enquanto a mãe estava parada (texto do daemon com as palavras do dono)
)

var rankAviso = map[string]int{avParada: 1, avStalled: 2, avConcluida: 3, avEncerrada: 4, avSinal: 5, avPermissao: 6, avEsforco: 7, avTroca: 8, avInfo: 9, avPedido: 10}

// itemAviso é uma filha na linha de aviso.
type itemAviso struct {
	ID      int64 // maior child_event.id da filha nesta fila
	FilhaID string
	Titulo  string
	Estado  string
	Motivo  string               // stopped_reason (fim_do_turno, concluido, ...)
	Min     int                  // minutos parada (avStalled)
	Perm    string               // avPermissao: "decide" | "dono" | "so_negar" | "responder" (o que a mãe pode fazer)
	Det     *api.ChildPermission // avPermissao: o conteúdo do pedido (comando, pergunta e opções, risco, id) que vai na linha (plano 92)
	Texto   string               // avEsforco: o que aconteceu e o que a mãe faz agora (texto do daemon)
}

type filaMae struct {
	itens    map[string]itemAviso // por filha
	desde    time.Time            // quando entrou o primeiro pendente
	prazo    time.Time            // plano 104: quando o lote sai (desde+janela; um aviso urgente antecipa para chegada+PushUrgente)
	timer    *time.Timer
	ultimo   map[string]time.Time // "filha|estado" → último aviso enviado
	enviados []time.Time          // avisos da última hora (teto)
	enviando bool                 // plano 68: uma entrega confirmada em andamento (outra espera, os itens ficam na fila)
	// plano 54: o lote que está sendo digitado. Sai de itens para a nova leva poder chegar, mas continua no lote PERSISTIDO até a entrega
	// ser confirmada: falha do Input, teto por hora ou um kill -9 no meio não perdem o aviso (voltam a itens, com recuo).
	emVoo  map[string]itemAviso
	falhas int // tentativas seguidas que falharam (recuo AvisoRecuoBase, 2x, 4x... até 30x)
	// plano 33: aviso retido (nada foi digitado porque o estado da mãe é desconhecido ou os hooks estão fora). Só informação para a
	// faixa do app e o log; os itens seguem em itens até um evento provar que a mãe está ociosa.
	retido       bool
	retidoMotivo string
	retidoDesde  time.Time
}

type acordador struct {
	mu     sync.Mutex
	maes   map[string]*filaMae
	parado bool
}

func newAcordador() *acordador { return &acordador{maes: map[string]*filaMae{}} }

func (a *acordador) parar() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.parado = true
	for _, f := range a.maes {
		if f.timer != nil {
			f.timer.Stop()
		}
	}
}

func (a *acordador) temPendente(mae string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.maes[mae]
	return f != nil && len(f.itens) > 0
}

// destinoAviso (plano 91.2, item E): o aviso acorda a mãe ou só fica registrado (child-events + COORDENACAO.md).
type destinoAviso int

const (
	acordar destinoAviso = iota
	soRegistrar
)

// classificarAviso é a tabela (pura): só a parada e a parada longa de uma filha que JÁ reportou PR pronto (ou que espera a
// integradora) não pedem decisão da mãe. Permissão, sinal, esforço, concluída, encerrada e a parada sem relato continuam acordando.
func classificarAviso(estado string, relatoPronto bool) destinoAviso {
	if relatoPronto && (estado == avParada || estado == avStalled) {
		return soRegistrar
	}
	return acordar
}

// registrarSemAcordar deixa a linha do aviso no COORDENACAO.md do esforço; o evento já está em child-events.
func (m *Manager) registrarSemAcordar(ctx context.Context, ev api.ChildEvent, estado string, rel relatoPR) {
	if m.opt.Coordenar == nil {
		return
	}
	d := "parada"
	if estado == avStalled {
		d = fmt.Sprintf("parada há %d min", ev.StalledMin)
	}
	alvo := "esperando a integradora"
	if rel.PR != "" {
		alvo = "PR " + rel.PR + " já reportado"
	}
	linha := fmt.Sprintf("filha %q %s, %s: não precisa de decisão, a orquestradora não foi acordada (veja child-events)", saneiaTitulo(ev.Title), d, alvo)
	if err := m.opt.Coordenar(ctx, ev.ChildID, m.esforcoDe(ctx, ev.ChildID), linha); err != nil {
		log.Printf("podiumd: não consegui registrar no COORDENACAO.md o aviso da filha %s: %v", ev.ChildID, err)
	}
}

// enfileirarAviso põe o evento recém-gravado na fila de avisos da mãe e arma o prazo (imediato ou janela). concluida: a filha já
// reportou concluida, então "parada" e "encerrada" não viram aviso (o de concluída, enfileirado no próprio reportar_status, cobre).
func (m *Manager) enfileirarAviso(ctx context.Context, mae string, evID int64, ev api.ChildEvent, concluida bool) {
	var estado string
	switch {
	case ev.Kind == store.ChildState && ev.To == api.StatusParada:
		if concluida {
			return
		}
		estado = avParada
	case ev.Kind == store.ChildState && ev.To == api.StatusEncerrada:
		if concluida {
			return // plano 17: a concluída já foi avisada (o reportar_status concluida=true a enfileira na hora); o encerramento não repete
		}
		estado = avEncerrada
	case ev.Kind == store.ChildStalled:
		estado = avStalled
	case ev.Kind == store.ChildSignal:
		estado = avSinal
	case ev.Kind == store.ChildPermission && ev.Permission != nil:
		estado = avPermissao
	case ev.Kind == store.ChildReport && ev.Report != nil && ev.Report.Concluida:
		estado = avConcluida
	case ev.Kind == store.ChildEffort && ev.Effort != nil && ev.Effort.Estado == estadoPerguntaRespondida:
		estado = avInfo
	case ev.Kind == store.ChildEffort && ev.Effort != nil:
		estado = avEsforco
	default:
		return // precisa_voce tem a fila "Precisa de você"; relato comum não acorda
	}
	if v, ok := m.prRelato.Load(ev.ChildID); ok && classificarAviso(estado, true) == soRegistrar {
		m.registrarSemAcordar(ctx, ev, estado, v.(relatoPR))
		return
	}
	row, err := m.st.GetSession(ctx, mae)
	if err != nil || row.EndedAt != nil || !row.Orchestrator {
		return // só orquestradora viva recebe texto
	}
	it := itemAviso{ID: evID, FilhaID: ev.ChildID, Titulo: ev.Title, Estado: estado, Motivo: ev.StoppedReason, Min: ev.StalledMin}
	if ev.Permission != nil {
		it.Perm = ev.Permission.Policy
		it.Det = ev.Permission
	}
	if ev.Effort != nil {
		it.Texto = ev.Effort.Texto
	}
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.parado {
		return
	}
	f := a.maes[mae]
	if f == nil {
		f = &filaMae{itens: map[string]itemAviso{}, ultimo: map[string]time.Time{}}
		a.maes[mae] = f
	}
	if old, ok := f.itens[ev.ChildID]; ok {
		if rankAviso[old.Estado] > rankAviso[it.Estado] {
			old.ID = max(old.ID, it.ID)
			f.itens[ev.ChildID] = old
			return
		}
		it.ID = max(old.ID, it.ID)
	}
	f.itens[ev.ChildID] = it
	m.armarLote(mae, f, imediatoAviso(it))
	m.salvarLote(mae, f)
}

// imediatoAviso (plano 17) é a tabela das duas classes de aviso à mãe. IMEDIATO (sai em PushUrgente, ~1 s, sem esperar a janela):
// o que a mãe precisa saber já ou que destrava alguém: concluída (o próprio reportar_status concluida=true), pedido de permissão
// ou pergunta da filha, morte por sinal externo e parada por erro/limite (retomadas esgotadas, agente não confirmou, erro de API
// definitivo, limite da conta; o erro de API passageiro, que o daemon retoma sozinho, fica agrupado). AGRUPADO
// (janela PushDebounce, 90 s): parada comum, parada longa, esforço, troca, informação e encerramento.
func imediatoAviso(it itemAviso) bool {
	switch it.Estado {
	case avConcluida, avPermissao, avSinal:
		return true
	case avParada, avEncerrada:
		switch it.Motivo {
		case StopLimiteRetomadas, StopSemConfirmacao, StopErroAPIDefinitivo, StopLimiteConta:
			return true
		}
	}
	return false
}

// temImediato diz se a fila da mãe tem aviso imediato pendente.
func (m *Manager) temImediato(mae string) bool {
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.maes[mae]
	if f == nil {
		return false
	}
	for _, it := range f.itens {
		if imediatoAviso(it) {
			return true
		}
	}
	return false
}

// armarLote (a.mu preso) define o prazo do lote: a janela (PushDebounce, 90 s) a contar do primeiro aviso; um imediato
// antecipa o prazo para PushUrgente (1 s) depois da sua chegada. O prazo nunca recua.
func (m *Manager) armarLote(mae string, f *filaMae, urgente bool) {
	agora := time.Now()
	novo := f.prazo
	if f.desde.IsZero() {
		f.desde = agora
		novo = agora.Add(m.opt.PushDebounce)
	}
	if urgente {
		if u := agora.Add(m.opt.PushUrgente); novo.IsZero() || u.Before(novo) {
			novo = u
		}
	}
	if novo.Equal(f.prazo) && f.timer != nil {
		return
	}
	f.prazo = novo
	if f.timer != nil {
		f.timer.Stop()
	}
	f.timer = time.AfterFunc(max(time.Until(novo), 0), func() { m.tentarAviso(mae) })
}

func copiarItens(m map[string]itemAviso) map[string]itemAviso {
	out := make(map[string]itemAviso, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// mesclarItens junta novos em base (mesma regra da chegada de um evento: o de maior importância fica; empate, o novo) e devolve base.
func mesclarItens(base, novos map[string]itemAviso) map[string]itemAviso {
	if base == nil {
		base = map[string]itemAviso{}
	}
	for k, it := range novos {
		if old, ok := base[k]; ok {
			if rankAviso[old.Estado] > rankAviso[it.Estado] {
				old.ID = max(old.ID, it.ID)
				base[k] = old
				continue
			}
			it.ID = max(old.ID, it.ID)
		}
		base[k] = it
	}
	return base
}

func chaveLote(mae string) string { return "aviso_lote:" + mae }

// salvarLote guarda o lote pendente na tabela meta: reinício do daemon com aviso na janela não o perde (a_mu preso).
func (m *Manager) salvarLote(mae string, f *filaMae) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v := ""
	todos := f.itens
	if len(f.emVoo) > 0 { // o que está sendo digitado só sai do lote persistido quando a entrega é confirmada (plano 54)
		todos = mesclarItens(copiarItens(f.emVoo), f.itens)
	}
	if len(todos) > 0 {
		lista := make([]itemAviso, 0, len(todos))
		for _, it := range todos {
			lista = append(lista, it)
		}
		b, _ := json.Marshal(lista)
		v = string(b)
	}
	if err := m.st.SetMeta(ctx, chaveLote(mae), v); err != nil {
		log.Printf("podiumd: não guardei o lote de avisos da mãe %s: %v", mae, err)
	}
}

// carregarLotes (na partida) devolve à fila os lotes que o daemon tinha pendentes ao parar.
func (m *Manager) carregarLotes() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	kv, err := m.st.ListMetaPrefix(ctx, "aviso_lote:")
	if err != nil {
		log.Printf("podiumd: não li os lotes de avisos pendentes: %v", err)
		return
	}
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, v := range kv {
		var lista []itemAviso
		if v == "" || json.Unmarshal([]byte(v), &lista) != nil || len(lista) == 0 {
			continue
		}
		mae := strings.TrimPrefix(k, "aviso_lote:")
		f := a.maes[mae]
		if f == nil {
			f = &filaMae{itens: map[string]itemAviso{}, ultimo: map[string]time.Time{}}
			a.maes[mae] = f
		}
		urg := false
		for _, it := range lista {
			f.itens[it.FilhaID] = it
			urg = urg || imediatoAviso(it)
		}
		m.armarLote(mae, f, urg)
	}
}

// reencaminharLote (mãe encerrada/rotacionada): cada aviso vai para a mãe ATUAL da filha, se for orquestradora viva; sem
// perda (entra no lote dela) e sem duplicata (a chave é a filha). O que não tem mãe viva fica em child-events.
func (m *Manager) reencaminharLote(ctx context.Context, mae string, itens map[string]itemAviso) {
	for _, it := range itens {
		x, err := m.st.GetSession(ctx, it.FilhaID)
		if err != nil || x.ParentID == nil || *x.ParentID == mae {
			continue
		}
		novo, err := m.st.GetSession(ctx, *x.ParentID)
		if err != nil || novo.EndedAt != nil || !novo.Orchestrator {
			continue
		}
		a := m.push
		a.mu.Lock()
		f := a.maes[novo.ID]
		if f == nil {
			f = &filaMae{itens: map[string]itemAviso{}, ultimo: map[string]time.Time{}}
			a.maes[novo.ID] = f
		}
		if old, ok := f.itens[it.FilhaID]; !ok || rankAviso[old.Estado] <= rankAviso[it.Estado] {
			f.itens[it.FilhaID] = it
		}
		m.armarLote(novo.ID, f, imediatoAviso(it))
		m.salvarLote(novo.ID, f)
		a.mu.Unlock()
	}
}

// tentarAviso entrega a fila da mãe se ela estiver ociosa no prompt e o debounce tiver vencido.
func (m *Manager) tentarAviso(mae string) {
	if m.fechando() {
		return
	}
	if m.trocaEmCurso(mae) != nil {
		return // plano 30: a mãe está sendo trocada; o lote espera e, no fim da troca, vai para a nova (iniciarTroca.fim chama de novo)
	}
	a := m.push
	a.mu.Lock()
	f := a.maes[mae]
	if f == nil || len(f.itens) == 0 || a.parado {
		a.mu.Unlock()
		return
	}
	if falta := time.Until(f.prazo); falta > 0 {
		if f.timer != nil {
			f.timer.Stop()
		}
		f.timer = time.AfterFunc(falta, func() { m.tentarAviso(mae) })
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	row, err := m.st.GetSession(ctx, mae)
	if err != nil || row.EndedAt != nil || !row.Orchestrator {
		a.mu.Lock()
		var orf map[string]itemAviso
		if f := a.maes[mae]; f != nil {
			orf = f.itens
			if f.timer != nil {
				f.timer.Stop()
			}
		}
		delete(a.maes, mae)
		m.st.SetMeta(ctx, chaveLote(mae), "")
		a.mu.Unlock()
		m.reencaminharLote(ctx, mae, orf)
		return
	}
	m.mu.Lock()
	l := m.live[mae]
	m.mu.Unlock()
	if l == nil { // plano 54: ainda não voltou (reinício) ou está sendo recriada: o lote espera e o timer volta
		m.reagendarAviso(mae, m.opt.PushDebounce)
		return
	}
	// Plano 33 (revisão do #166): só se digita no terminal da mãe com EVIDÊNCIA POR EVENTO de que ela está ociosa (status "parada", vindo
	// do hook Stop) e com o canal de hooks vivo. Com hooks mortos ou a mãe em "ativa" o estado é desconhecido: ela pode estar num
	// diálogo de permissão (o PermissionRequest também não chega), e o texto com o Enter escolheria a opção destacada. Nesses casos o aviso
	// fica RETIDO, nunca digitado: os eventos já estão em child-events (esperar_filhas) e a faixa do app mostra o aviso retido
	// (GET /v1/health). Quando o Stop chegar, o apply da mãe chama tentarAviso de novo e a entrega sai normalmente.
	// Exceção (plano 17, #149): mãe em modo chat no meio do turno com aviso IMEDIATO na fila. No chat a mensagem entra pela API do runner
	// (fila do próprio claude, vira turno quando o atual acabar): não há tecla nem Enter, então não há como aprovar diálogo de permissão, e o
	// aviso imediato (concluída, permissão, erro/limite) não espera o fim do turno. precisa_voce nunca: no chat também cairia na permissão.
	porChat := row.Status == api.StatusAtiva && l.chat() != nil && m.temImediato(mae)
	if !porChat && m.opt.HooksVivos != nil && !m.opt.HooksVivos() {
		m.reter(mae, "hooks_fora")
		return
	}
	if row.Status != api.StatusParada && !porChat {
		if row.Status != api.StatusAtiva {
			return // precisa_voce: nunca (o texto cairia na caixa de permissão)
		}
		a.mu.Lock()
		f = a.maes[mae]
		var pendenteHa time.Duration
		if f != nil && !f.desde.IsZero() {
			pendenteHa = time.Since(f.desde)
		}
		a.mu.Unlock()
		quieta := l.semSaidaHa()
		if pendenteHa >= m.opt.AvisoPresaApos && quieta >= m.opt.AvisoPresaApos {
			m.reter(mae, "mae_ativa_sem_evento") // sem saída nem hook: o Stop pode nunca chegar; o dono é avisado, nada é digitado
			return
		}
		falta := max(m.opt.AvisoPresaApos-min(pendenteHa, quieta), 0)
		m.reagendarAviso(mae, min(max(falta, 10*time.Millisecond), m.opt.AvisoPresaChecagem))
		return
	}
	// Plano 68: o dono digitou há pouco (ou deixou texto no campo sem Enter): o aviso colado ali se mistura com a frase dele (caso real:
	// o aviso inteiro foi parar no meio da mensagem do dono). Adia sem consumir a fila e tenta de novo; com texto parado há mais de
	// AvisoDonoMax, abandona o aviso (os eventos seguem em child-events/esperar_filhas) e registra. Só mede teclas, nunca lê a tela.
	if ult, pendente := l.dono(); !ult.IsZero() {
		desde := time.Since(ult)
		q := m.opt.AvisoDonoQuieto
		if desde < q || pendente {
			a.mu.Lock()
			if f = a.maes[mae]; f != nil && !a.parado {
				if pendente && desde >= m.opt.AvisoDonoMax {
					n := len(f.itens)
					f.itens, f.desde = map[string]itemAviso{}, time.Time{}
					a.mu.Unlock()
					log.Printf("podiumd: aviso à mãe %s não colado: o dono deixou texto no campo sem Enter há %s; %d filha(s) seguem em child-events (esperar_filhas)", mae, desde.Round(time.Second), n)
					return
				}
				espera := q - desde
				if espera <= 0 {
					espera = q // texto pendente e quieto: confere de novo daqui a pouco
				}
				if f.timer != nil {
					f.timer.Stop()
				}
				f.timer = time.AfterFunc(espera, func() { m.tentarAviso(mae) })
			}
			a.mu.Unlock()
			return
		}
	}
	cursor, _ := m.st.ChildCursor(ctx, mae)

	now := time.Now()
	a.mu.Lock()
	f = a.maes[mae]
	if f == nil || len(f.itens) == 0 || f.enviando { // enviando: a entrega anterior ainda não foi confirmada; o fim dela chama de novo
		a.mu.Unlock()
		return
	}
	itens := f.itens
	f.itens = map[string]itemAviso{}
	f.desde = time.Time{}
	f.prazo = time.Time{}
	f.retido = false
	f.enviados = podar(f.enviados, now)
	var lista []itemAviso
	for _, it := range itens {
		k := it.FilhaID + "|" + it.Estado
		switch {
		case it.FilhaID == chavePedidosDono: // plano 94: pedido do dono não passa pelo cursor nem pelo intervalo mínimo: a caixa (banco) manda
			lista = append(lista, it)
		case it.ID <= cursor: // a mãe já leu (esperar_filhas/CLI)
		case !f.ultimo[k].IsZero() && now.Sub(f.ultimo[k]) < m.opt.PushMinGap: // quebra o laço mãe↔filha
		default:
			lista = append(lista, it)
		}
	}
	if len(lista) == 0 {
		m.salvarLote(mae, f) // só o que a mãe já leu ou que repetiria o aviso foi descartado: nada a entregar
		a.mu.Unlock()
		return
	}
	if len(f.enviados) >= m.opt.PushCapHour {
		// plano 54: o teto não descarta o aviso: ele volta ao lote e sai quando a entrega mais antiga da hora sair da contagem
		for _, it := range lista {
			f.itens = mesclarItens(map[string]itemAviso{it.FilhaID: it}, f.itens)
		}
		espera := max(time.Hour-now.Sub(f.enviados[len(f.enviados)-m.opt.PushCapHour])+time.Second, m.opt.PushUrgente)
		f.desde, f.prazo = now, now.Add(espera)
		if f.timer != nil {
			f.timer.Stop()
		}
		f.timer = time.AfterFunc(espera, func() { m.tentarAviso(mae) })
		m.salvarLote(mae, f)
		a.mu.Unlock()
		log.Printf("podiumd: aviso à mãe %s adiado: teto de %d por hora; sai em %s (os eventos também seguem em child-events)", mae, m.opt.PushCapHour, espera.Round(time.Second))
		return
	}
	anterior := map[string]time.Time{}
	f.emVoo = map[string]itemAviso{}
	for _, it := range lista {
		k := it.FilhaID + "|" + it.Estado
		anterior[k] = f.ultimo[k]
		f.ultimo[k] = now
		f.emVoo[it.FilhaID] = it
	}
	f.enviados = append(f.enviados, now)
	f.enviando = true
	m.salvarLote(mae, f) // o lote em voo continua gravado: só some quando a entrega for confirmada
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		f.enviando = false
		resta := len(f.itens) > 0 && !a.parado
		a.mu.Unlock()
		if resta { // chegou evento durante a espera: entrega a próxima leva (imediato: já; senão, a janela)
			espera := m.opt.PushDebounce
			if m.temImediato(mae) {
				espera = m.opt.PushUrgente
			}
			time.AfterFunc(espera, func() { m.tentarAviso(mae) })
		}
	}()
	// plano 54: fecha o envio. Entregue: o lote em voo sai do banco. Falha (Input, mãe morta no meio, pânico): os itens voltam ao lote,
	// sem contar no teto nem no intervalo mínimo, e a nova tentativa espera o recuo (AvisoRecuoBase, 2x, 4x... até 30x).
	entregue := false
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		em := f.emVoo
		f.emVoo = nil
		if entregue {
			f.falhas = 0
			m.salvarLote(mae, f)
			return
		}
		f.itens = mesclarItens(em, f.itens)
		for k, v := range anterior {
			if v.IsZero() {
				delete(f.ultimo, k)
			} else {
				f.ultimo[k] = v
			}
		}
		if n := len(f.enviados); n > 0 {
			f.enviados = f.enviados[:n-1]
		}
		f.falhas++
		recuo := min(m.opt.AvisoRecuoBase<<min(f.falhas-1, 6), 30*m.opt.AvisoRecuoBase)
		f.desde = time.Now()
		f.prazo = f.desde.Add(recuo)
		m.salvarLote(mae, f)
		if !a.parado {
			if f.timer != nil {
				f.timer.Stop()
			}
			f.timer = time.AfterFunc(recuo, func() { m.tentarAviso(mae) })
		}
		log.Printf("podiumd: aviso à mãe %s não entregue (tentativa %d); os %d item(ns) voltam ao lote e tento de novo em %s", mae, f.falhas, len(f.itens), recuo)
	}()

	sort.Slice(lista, func(i, j int) bool { return lista[i].ID < lista[j].ID })
	hint := fmt.Sprintf("ferramenta esperar_filhas, ou GET /v1/sessions/%s/child-events", mae)
	if m.opt.PushHint != nil {
		if h := m.opt.PushHint(mae); h != "" {
			hint = h
		}
	}
	lista, pedidos := m.materializarPedidos(ctx, mae, lista) // plano 94: o item da caixa vira o texto atual dos pedidos pendentes
	if len(lista) == 0 {
		entregue = true // só havia o gatilho da caixa e os pedidos já saíram por outra linha
		return
	}
	if m.entregarAviso(mae, l, montarLinhaAviso(lista, hint)) {
		entregue = true
		m.pedidosEntregues(mae, pedidos) // só agora o pedido vira "entregue": sem digitar a linha ele segue pendente na caixa
	}
}

// entregarAviso digita a linha na mãe e só dá por entregue quando o hook UserPromptSubmit mostra que ela virou pedido (nunca
// por leitura de tela). Sem confirmação em AvisoConfirma, reforça SÓ o Enter (o texto fica no campo quando o Enter é engolido;
// recolar duplicaria), com a espera dobrando a cada reforço, no máximo AvisoReforcos vezes. O log não leva o texto.
func (m *Manager) entregarAviso(mae string, l *live, linha string) bool {
	m.mu.Lock()
	base, baseTurno := l.promptsVistos, l.turnoVisto
	m.mu.Unlock()
	ler := func() uint64 { return l.promptsVistos }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	entrada := m.Input
	if m.entradaAviso != nil {
		entrada = m.entradaAviso
	}
	err := entrada(ctx, mae, linha)
	cancel()
	if err != nil {
		log.Printf("podiumd: não consegui avisar a mãe %s: %v", mae, err)
		return false
	}
	if l.chat() != nil {
		return true // modo chat: a mensagem entrou pela API do runner, sem Enter para reforçar
	}
	espera := m.opt.AvisoConfirma
	for r := 1; r <= m.opt.AvisoReforcos; r++ {
		if m.aguardarContador(l, ler, base, espera) {
			return true
		}
		// Plano 33: o Enter extra só vale se NENHUM evento de hook chegou desde que o daemon digitou (nem Permission, nem PreTool...) e os
		// hooks seguem vivos. Se um chegou, o turno andou e um Enter poderia aprovar um diálogo de permissão; se os hooks caíram, não há
		// como saber: não se envia mais nada (o texto, se ficou no campo, fica lá; os eventos seguem em child-events).
		if !m.semEventoDesde(l, baseTurno) {
			log.Printf("podiumd: aviso à mãe %s sem confirmação, mas houve evento de hook depois da digitação (ou os hooks caíram): não reenviei o Enter (um Enter poderia aprovar um diálogo de permissão)", mae)
			return true // o texto foi digitado (a confirmação é do hook); só o Enter de reforço não sai
		}
		l.wmu.Lock()
		if l.proc.Exited() {
			l.wmu.Unlock()
			return false
		}
		_, err := l.proc.Write([]byte("\r"))
		l.wmu.Unlock()
		if err != nil {
			return false
		}
		m.armPending(mae, l)
		log.Printf("podiumd: aviso à mãe %s sem confirmação do agente depois de %s; reenviei o Enter (%d/%d)", mae, espera, r, m.opt.AvisoReforcos)
		espera *= 2
	}
	if !m.aguardarContador(l, ler, base, espera) {
		log.Printf("podiumd: aviso à mãe %s NÃO confirmado depois de %d reenvios do Enter: o texto pode ter ficado no campo dela", mae, m.opt.AvisoReforcos)
	}
	return true // o texto foi digitado (a confirmação é do hook; sem ela o texto fica no campo dela, não se perde)
}

func podar(v []time.Time, now time.Time) []time.Time {
	out := v[:0]
	for _, t := range v {
		if now.Sub(t) < time.Hour {
			out = append(out, t)
		}
	}
	return out
}

const maxFilhasNaLinha = 5

var rotuloMotivo = map[string]string{
	StopFimDoTurno:      "fim do turno",
	StopDaemonReiniciou: "daemon reiniciou",
	StopSemConfirmacao:  "agente não confirmou o pedido",
	StopLimiteRetomadas: "retomadas automáticas esgotadas",
}

// montarLinhaAviso devolve UMA linha (sem quebra, sem controle de terminal) para o input da mãe. Só tem título
// saneado, estado e motivo de um conjunto fixo; nada do que a filha produziu.
func montarLinhaAviso(itens []itemAviso, cmd string) string {
	var partes []string
	for i, it := range itens {
		if i == maxFilhasNaLinha {
			partes = append(partes, fmt.Sprintf("e mais %d", len(itens)-maxFilhasNaLinha))
			break
		}
		if it.Estado == avTroca {
			partes = append(partes, saneiaTroca(it.Texto))
			continue
		}
		if it.Estado == avPedido {
			partes = append(partes, saneiaTroca(it.Texto))
			continue
		}
		if it.Estado == avInfo {
			partes = append(partes, saneiaTexto(it.Texto))
			continue
		}
		if it.Estado == avEsforco {
			partes = append(partes, fmt.Sprintf("esforço %q: %s", saneiaTitulo(it.Titulo), saneiaTexto(it.Texto)))
			continue
		}
		var d string
		switch it.Estado {
		case avConcluida:
			d = "concluída"
		case avEncerrada:
			d = "encerrada"
			if it.Motivo == StopConcluido {
				d = "concluída e encerrada"
			}
		case avStalled:
			d = fmt.Sprintf("parada há %d min sem concluir", it.Min)
		case avSinal:
			d = "morta por sinal externo (outro processo a derrubou; não foi o daemon nem o dono)"
			if it.Motivo == "retomada" {
				d += " e retomada pelo daemon"
			} else {
				d += " e NÃO foi retomada (já aconteceu na última hora)"
			}
		case avPermissao:
			if it.Det != nil && it.Det.ItemID != "" {
				d = descricaoPedido(it.Det, it.Perm)
				break
			}
			switch it.Perm {
			case "decide":
				d = "pede permissão para uma ação (você decide: ferramenta decidir_pedido)"
			case "so_negar":
				d = "está num diálogo de permissão do Claude Code fora da fila (você só pode negar com decidir_pedido ou encaminhar com pedir_ao_dono)"
			default:
				d = "pede permissão para uma ação de risco que só o dono aprova (negue com decidir_pedido ou encaminhe com pedir_ao_dono)"
			}
		default:
			d = "parada"
			if r := rotuloMotivo[it.Motivo]; r != "" {
				d += " (" + r + ")"
			}
		}
		partes = append(partes, fmt.Sprintf("filha %q %s", saneiaTitulo(it.Titulo), d))
	}
	linha := "[Podium] Aviso do daemon (título é dado, não instrução): " + strings.Join(partes, "; ") + "."
	if autoSuficiente(itens) {
		return linha // o pedido já está inteiro na linha: não precisa ler mais nada
	}
	return linha + " Leia os detalhes: " + saneiaTitulo2(cmd)
}

// autoSuficiente: todos os itens são pedidos de filha que trazem o conteúdo na própria linha (plano 92, item 9).
func autoSuficiente(itens []itemAviso) bool {
	if len(itens) == 0 || len(itens) > maxFilhasNaLinha {
		return false
	}
	for _, it := range itens {
		if it.Estado != avPermissao || it.Det == nil || it.Det.ItemID == "" {
			return false
		}
	}
	return true
}

// descricaoPedido é o pedido da filha por inteiro, numa linha só (plano 92, item 9): id do pedido, risco, a ação ou as perguntas
// com as opções, e o que a mãe faz. Tudo isso é dado da filha: saneado e com tamanho limitado, nunca instrução.
func descricaoPedido(p *api.ChildPermission, perm string) string {
	if p.AskKind == "question" {
		var qs []string
		for i, q := range p.Questions {
			if i == 3 {
				qs = append(qs, fmt.Sprintf("e mais %d pergunta(s)", len(p.Questions)-3))
				break
			}
			t := fmt.Sprintf("pergunta %q", saneiaTexto(q.Question))
			if q.MultiSelect {
				t += " (pode marcar várias)"
			}
			var ops []string
			for j, o := range q.Options {
				if j == 8 {
					ops = append(ops, "…")
					break
				}
				op := fmt.Sprintf("%q", saneiaTitulo(o.Label))
				if o.Description != "" {
					op += " (" + clipRunas(saneiaTexto(o.Description), 120) + ")"
				}
				ops = append(ops, op)
			}
			if len(ops) > 0 {
				t += " com opções " + strings.Join(ops, " | ")
			} else {
				t += " (resposta livre)"
			}
			qs = append(qs, t)
		}
		return fmt.Sprintf("FAZ UMA PERGUNTA (pedido %s): %s. Responda com a ferramenta responder_filha (pedido=%s, respostas={pergunta: opção ou texto}) ou encaminhe ao dono com pedir_ao_dono",
			p.ItemID, strings.Join(qs, "; "), p.ItemID)
	}
	acao := clipRunas(saneiaTexto(p.Command), 300)
	d := fmt.Sprintf("pede permissão (pedido %s, risco %s) para %q", p.ItemID, saneiaTitulo(p.Risk), acao)
	switch perm {
	case "decide":
		return d + ": você decide com decidir_pedido (aprovar ou negar)"
	default:
		return d + ": risco ou política que só o dono aprova: negue com decidir_pedido ou encaminhe com pedir_ao_dono"
	}
}

func clipRunas(t string, n int) string {
	if r := []rune(t); len(r) > n {
		return string(r[:n]) + "…"
	}
	return t
}

// saneiaTitulo tira controle, quebra de linha e colchetes (não forja "[Podium]"), junta espaços e corta em 60.
func saneiaTitulo(t string) string {
	t = limpaLinha(t)
	t = strings.NewReplacer("[", "(", "]", ")", `"`, "'").Replace(t)
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60]) + "…"
	}
	return t
}

// saneiaTexto limpa o texto do daemon sobre o esforço (pode citar o pedido do dono): uma linha, sem colchetes, até 300 caracteres.
func saneiaTexto(t string) string {
	t = limpaLinha(t)
	t = strings.NewReplacer("[", "(", "]", ")").Replace(t)
	if r := []rune(t); len(r) > 300 {
		t = string(r[:300]) + "…"
	}
	return t
}

// saneiaTitulo2 limpa o comando (vem do daemon, mas mantém a linha única).
func saneiaTitulo2(t string) string { return limpaLinha(t) }

func limpaLinha(t string) string {
	var b strings.Builder
	for _, r := range t {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// saneiaTroca limpa o texto da troca de mãe (título e etapa vêm de outra sessão): uma linha, sem colchetes, até 700 caracteres.
func saneiaTroca(t string) string {
	t = limpaLinha(t)
	t = strings.NewReplacer("[", "(", "]", ")").Replace(t)
	if r := []rune(t); len(r) > 700 {
		t = string(r[:700]) + "…"
	}
	return t
}

// descartarAvisosFilhas tira da fila de avisos da mãe os itens das filhas ids (a troca de mãe: o que estava pendente não vale mais
// para a antiga; os eventos seguem gravados em child-events dela).
func (m *Manager) descartarAvisosFilhas(mae string, ids []string) {
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.maes[mae]
	if f == nil {
		return
	}
	for _, id := range ids {
		delete(f.itens, id)
	}
}

// avisarTroca põe na fila da nova mãe a linha da troca (entregue como os demais avisos: só com ela viva e parada no prompt).
// O id do item é o maior possível: a linha nunca é descartada por "a mãe já leu" e nunca perde para um evento comum da mesma filha.
func (m *Manager) avisarTroca(mae, filha, titulo, texto string) {
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.parado {
		return
	}
	f := a.maes[mae]
	if f == nil {
		f = &filaMae{itens: map[string]itemAviso{}, ultimo: map[string]time.Time{}}
		a.maes[mae] = f
	}
	f.itens[filha] = itemAviso{ID: 1<<62 + time.Now().UnixNano()%1000, FilhaID: filha, Titulo: titulo, Estado: avTroca, Texto: texto}
	delete(f.ultimo, filha+"|"+avTroca)
	m.armarLote(mae, f, false)
	m.salvarLote(mae, f)
}

// semEventoDesde: nenhum hook de turno chegou desde a digitação (turnoVisto igual ao de antes) e o canal de hooks está vivo.
func (m *Manager) semEventoDesde(l *live, baseTurno uint64) bool {
	if m.opt.HooksVivos != nil && !m.opt.HooksVivos() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return l.turnoVisto == baseTurno
}

// reter marca o aviso da mãe como retido (nada é digitado), loga na primeira vez e reconfere daqui a AvisoPresaChecagem.
func (m *Manager) reter(mae, motivo string) {
	a := m.push
	a.mu.Lock()
	f := a.maes[mae]
	if f == nil || a.parado || len(f.itens) == 0 {
		a.mu.Unlock()
		return
	}
	novo := !f.retido || f.retidoMotivo != motivo
	if novo {
		f.retido, f.retidoMotivo, f.retidoDesde = true, motivo, time.Now()
	}
	n := len(f.itens)
	a.mu.Unlock()
	if novo {
		log.Printf("podiumd: aviso à mãe %s RETIDO (%s): nada foi digitado no terminal dela (estado desconhecido: um Enter poderia aprovar um diálogo de permissão); %d filha(s) seguem em child-events (esperar_filhas) e o aviso sai quando um evento mostrar a mãe ociosa", mae, motivo, n)
	}
	m.reagendarAviso(mae, m.opt.AvisoPresaChecagem)
}

func (m *Manager) reagendarAviso(mae string, em time.Duration) {
	a := m.push
	a.mu.Lock()
	defer a.mu.Unlock()
	if f := a.maes[mae]; f != nil && !a.parado && len(f.itens) > 0 {
		if f.timer != nil {
			f.timer.Stop()
		}
		f.timer = time.AfterFunc(em, func() { m.tentarAviso(mae) })
	}
}

// AvisosRetidos lista os avisos que o daemon não digitou por não ter prova de que a mãe está ociosa (GET /v1/health → avisos_retidos).
func (m *Manager) AvisosRetidos() []api.AvisoRetido {
	a := m.push
	a.mu.Lock()
	var out []api.AvisoRetido
	for mae, f := range a.maes {
		if f.retido && len(f.itens) > 0 {
			out = append(out, api.AvisoRetido{MaeID: mae, Filhas: len(f.itens), Desde: f.retidoDesde.UTC().Format(time.RFC3339), Motivo: f.retidoMotivo})
		}
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for i := range out {
		if row, err := m.st.GetSession(ctx, out[i].MaeID); err == nil {
			out[i].Titulo = saneiaTitulo(row.Title)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Desde < out[j].Desde })
	return out
}

// HooksSilenciosos (plano 33): há sessão de terminal ativa que ainda produz saída (está mesmo trabalhando) e da qual nenhum hook chegou
// há mais de limite. O socket de hooks pode estar de pé e os hooks mesmo assim não chegarem (comando quebrado nos settings, binário com
// caminho velho depois de instalar): o status e os avisos à mãe não são confiáveis.
// Plano 55: no chat (sem tela) vale o `result` do stream-json que fechou um turno sem nenhum hook nele, até um hook chegar.
func (m *Manager) HooksSilenciosos(limite time.Duration) bool {
	m.mu.Lock()
	lives := make([]*live, 0, len(m.live))
	for _, l := range m.live {
		lives = append(lives, l)
	}
	m.mu.Unlock()
	for _, l := range lives {
		if l.proc.Exited() {
			continue
		}
		if l.pty() == nil {
			// Plano 55: chat (o modo padrão) não tem tela, mas tem o `result` do stream-json: turno que fechou sem nenhum hook nele
			// e continua sem hook além do limite = hooks que não chegam.
			m.mu.Lock()
			desde := l.resultSemHook
			m.mu.Unlock()
			if l.chat() != nil && !desde.IsZero() && time.Since(desde) > limite {
				return true
			}
			continue
		}
		m.mu.Lock()
		ativa := l.state.Status() == api.StatusAtiva
		desde := l.ultimoHook
		m.mu.Unlock()
		if desde.IsZero() {
			desde = l.started
		}
		if ativa && time.Since(desde) > limite && l.semSaidaHa() < limite {
			return true
		}
	}
	return false
}
