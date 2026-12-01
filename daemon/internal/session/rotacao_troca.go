package session

import (
	"context"
	"fmt"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 30 (revisão do PR #160): duas travas da troca automática.
//
//  1. Sessão "em troca": do momento em que a nova começa a abrir até a antiga sair, o texto que chegaria à antiga (Input, aviso à mãe)
//     espera o fim da troca e vai para a NOVA; o lote de avisos da orquestradora é reencaminhado depois. Sem isso o turno entrava na antiga
//     e morria com o endAs.
//  2. Backoff da troca automática: se a nova não abre (pasta ou conta sumiu, launch falhou), a varredura não repete a tentativa a cada
//     30 s. Tentativas com intervalo crescente, no máximo maxTentativasTroca, e o dono é avisado na primeira falha e ao desistir.

const (
	maxTentativasTroca = 5
	backoffTrocaBase   = time.Minute
	backoffTrocaTeto   = 30 * time.Minute
)

// falhaTroca é o estado do backoff de uma sessão (só a troca automática; a troca pedida pelo dono ignora e zera).
type falhaTroca struct {
	n        int
	proxima  time.Time
	desistiu bool
}

// iniciarTroca marca a sessão como "em troca" e devolve o fim: desmarca, solta quem espera e dá a vez ao lote de avisos dela (se a
// antiga já saiu, o lote vai para a nova; se a troca falhou, a antiga segue e entrega normalmente).
func (m *Manager) iniciarTroca(id string) (fim func()) {
	ch := make(chan struct{})
	m.trocaMu.Lock()
	if m.trocando == nil {
		m.trocando = map[string]chan struct{}{}
	}
	m.trocando[id] = ch
	m.trocaMu.Unlock()
	return func() {
		m.trocaMu.Lock()
		if m.trocando[id] == ch {
			delete(m.trocando, id)
		}
		m.trocaMu.Unlock()
		close(ch)
		if m.push.temPendente(id) {
			go m.tentarAviso(id)
		}
	}
}

// trocaEmCurso devolve o canal que fecha quando a troca da sessão termina; nil se ela não está em troca.
func (m *Manager) trocaEmCurso(id string) <-chan struct{} {
	m.trocaMu.Lock()
	defer m.trocaMu.Unlock()
	return m.trocando[id]
}

// confirmarParadaSobTrava (plano 53, E19) roda logo depois de iniciarTroca e ANTES de a nova abrir com o prompt. Um input em voo
// (já escrito no terminal, ainda aplicando o status) segura a escrita da antiga (wmu): esperamos ele terminar e só então lemos o
// status. A partir daqui a sessão está "em troca" e todo texto novo espera a troca, então a antiga não volta a trabalhar sem a
// gente saber. Sem isso a nova abria com a antiga já ativa e as duas trabalhavam na mesma pasta. Voltou a trabalhar: RotacaoError
// (a troca é repetida quando ela parar de novo, pela parada ou pela varredura).
func (m *Manager) confirmarParadaSobTrava(ctx context.Context, id string) error {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l != nil {
		l.wmu.Lock()
		defer l.wmu.Unlock()
	}
	cur, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if cur.EndedAt == nil && cur.Status != api.StatusParada {
		return &RotacaoError{"a sessão voltou a trabalhar (" + cur.Status + ") antes de a nova abrir: espero ela parar de novo"}
	}
	return nil
}

// aindaParada confere, sob lifeMu e logo antes do endAs, que a antiga continua parada no prompt. Se voltou a trabalhar, encerrá-la
// cortaria o turno no meio: a nova fica (a chave rot:<id> a reaproveita) e a antiga sai quando a troca for repetida depois do turno.
func (m *Manager) aindaParada(ctx context.Context, id string) error {
	cur, err := m.st.GetSession(ctx, id)
	if err != nil {
		return err
	}
	if cur.EndedAt == nil && cur.Status != api.StatusParada {
		return &RotacaoError{"a sessão voltou a trabalhar (" + cur.Status + ") durante a troca: não encerro no meio do turno; a nova já está aberta e a antiga sai quando parar"}
	}
	return nil
}

// trocaAdiadaPorFalha: a troca automática desta sessão está em backoff (ou desistiu).
func (m *Manager) trocaAdiadaPorFalha(id string) bool {
	m.trocaMu.Lock()
	defer m.trocaMu.Unlock()
	f := m.trocaFalhas[id]
	return f != nil && (f.desistiu || time.Now().Before(f.proxima))
}

func (m *Manager) limparFalhaTroca(id string) {
	m.trocaMu.Lock()
	delete(m.trocaFalhas, id)
	m.trocaMu.Unlock()
}

// registrarFalhaTroca conta a falha da troca automática, agenda a próxima tentativa (backoff dobrando) e avisa o dono na primeira falha
// e ao desistir. Chamada só com erro que não é RotacaoError (esse é um "ainda não" esperado, não falha).
func (m *Manager) registrarFalhaTroca(x store.Session, err error) {
	m.trocaMu.Lock()
	if m.trocaFalhas == nil {
		m.trocaFalhas = map[string]*falhaTroca{}
	}
	f := m.trocaFalhas[x.ID]
	if f == nil {
		f = &falhaTroca{}
		m.trocaFalhas[x.ID] = f
	}
	f.n++
	espera := backoffTrocaBase << (f.n - 1)
	if espera > backoffTrocaTeto || espera <= 0 {
		espera = backoffTrocaTeto
	}
	f.proxima = time.Now().Add(espera)
	desistiu := f.n >= maxTentativasTroca
	f.desistiu = desistiu
	n := f.n
	m.trocaMu.Unlock()

	var msg string
	switch {
	case desistiu:
		msg = fmt.Sprintf("A troca automática da sessão “%s” falhou %d vezes (%v) e o Podium parou de tentar: ela continua nesta sessão. Envie uma mensagem a ela para tentar de novo ou abra uma sessão nova a partir do ESTADO.", saneiaTitulo(x.Title), n, err)
	case n == 1:
		msg = fmt.Sprintf("A troca automática da sessão “%s” não conseguiu abrir a sessão nova (%v). A sessão continua nesta; tento de novo em %d min (até %d vezes).", saneiaTitulo(x.Title), err, int(espera.Minutes()), maxTentativasTroca)
	default:
		return
	}
	m.emit(api.EventSessionRotation, api.SessionRotationData{SessionID: x.ID, Message: msg})
}
