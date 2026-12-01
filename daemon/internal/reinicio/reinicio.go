// Package reinicio (plano 93) ajuda o dono a saber QUANDO reiniciar o podiumd: detecta que o binário instalado difere do que roda
// (restart_pending), expõe isso em GET /v1/status e, só com o dono tendo autorizado (preferência reiniciar_ocioso), reinicia sozinho
// quando nenhuma sessão está ativa ou precisando dele por N minutos. Nunca reinicia com sessão em turno.
//
// Plano 75: a preferência `dreno` segura os turnos novos (fila no session) e reinicia quando os atuais terminam, com teto de 15 min;
// estourou, libera a fila e tenta de novo em 30 min. Depois da subida confere a saúde e volta ao binário anterior se ela falhar
// (plano 75c: esse rollback é reinício obrigatório, com prazo e limite de tentativas).
package reinicio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
)

// OciosoPadrao é o tempo sem sessão ativa ou precisa_voce antes do reinício automático.
const OciosoPadrao = 10 * time.Minute

// Dreno (plano 75): teto padrão de espera dos turnos, intervalo da nova tentativa depois do teto e entre dois reinícios.
const (
	TetoDrenoPadrao = 15 * time.Minute
	ReesperaDreno   = 30 * time.Minute
	EntreReinicios  = 30 * time.Minute

	MetaTetoDreno = "reinicio_dreno_teto_s" // segundos; o dono (ou o teste) ajusta; ausente/ inválido = 15 min
	metaUltimo    = "reinicio_dreno_ultimo" // RFC 3339 do último reinício por dreno (sobrevive ao reinício)
	metaSubida    = "reinicio_dreno_subida" // marca "subi depois de um reinício por dreno: confira a saúde"
	metaRollbacks = "reinicio_rollbacks"    // plano 75c: rollbacks seguidos sem uma subida saudável no meio

	// LimiteRollbacks: depois de tantos rollbacks seguidos o daemon para de voltar (fica no binário atual e só avisa; sem laço).
	LimiteRollbacks = 2
	// PrazoRollbackPadrao: quanto o rollback espera um turno realmente em andamento terminar antes de sair mesmo assim.
	PrazoRollbackPadrao = 10 * time.Minute
)

// Binario compara o executável do daemon como estava ao subir com o que está em disco agora (o instalador troca o arquivo sem
// reiniciar o serviço). Barato: só relê o conteúdo quando mtime ou tamanho mudam.
type Binario struct {
	path string

	mu    sync.Mutex
	hash0 string
	mt    time.Time
	size  int64
	hash  string // hash do conteúdo visto na última mudança de mtime/tamanho
}

// NovoBinario tira o retrato do arquivo (hash do conteúdo) no início do daemon.
func NovoBinario(path string) (*Binario, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	h, err := hashArquivo(path)
	if err != nil {
		return nil, err
	}
	return &Binario{path: path, hash0: h, hash: h, mt: fi.ModTime(), size: fi.Size()}, nil
}

func hashArquivo(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Pendente diz se o arquivo instalado tem conteúdo diferente do que o daemon carregou. Arquivo sumido ou ilegível (instalação no
// meio) conta como não pendente: não dá para afirmar, e reiniciar sem binário não ajuda.
func (b *Binario) Pendente() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	fi, err := os.Stat(b.path)
	if err != nil {
		return false
	}
	if !fi.ModTime().Equal(b.mt) || fi.Size() != b.size {
		h, err := hashArquivo(b.path)
		if err != nil {
			return false
		}
		b.mt, b.size, b.hash = fi.ModTime(), fi.Size(), h
	}
	return b.hash != b.hash0
}

// Estado é o que o vigia precisa saber das sessões.
type Estado struct {
	Ativas      int    // em turno agora (inclui Esperando e os ocupantes extras)
	Esperando   int    // das Ativas: orquestradoras paradas no esperar_filhas (entre turnos; o resume as retoma)
	PrecisaVoce int    // esperando o dono
	Viva        string // qualquer sessão viva (onde o cartão ao dono aparece); "" se não há nenhuma
}

// Motor é a parte do motor de automações que o vigia usa.
type Motor interface {
	Pref(ctx context.Context, tipo string) (string, error)
	Decidir(ctx context.Context, p automacao.Pedido) (automacao.Decisao, error)
	Registrar(ctx context.Context, sessao, esforco, tipo, porque string) error
}

// Dreno é o portão de turnos novos do session.Manager.
type Dreno interface {
	IniciarDreno(desde, teto time.Time)
	EncerrarDreno(ctx context.Context) int
	DrenoInfo() (ativo bool, desde, teto time.Time, fila int)
}

// Meta é o par chave/valor persistente (store.Store).
type Meta interface {
	GetMeta(ctx context.Context, key string) (string, error)
	SetMeta(ctx context.Context, key, value string) error
}

// Extra é um ocupante a mais que impede o reinício (plano 66: funcionários rodando). Devolve quantos e uma descrição curta.
type Extra func(ctx context.Context) (int, string)

// Vigia decide o reinício quando ocioso.
type Vigia struct {
	Binario interface{ Pendente() bool }
	Estado  func(ctx context.Context) (Estado, error)
	Motor   Motor
	// Sair pede o encerramento limpo do daemon (SIGTERM para si mesmo); o launchd o sobe de novo e RestoreOnStart retoma as sessões.
	Sair func()
	// Ocioso é o tempo sem sessão ativa/precisa_voce (padrão 10 min). Atraso separa o registro do porquê da saída (padrão 1,5 s).
	Ocioso time.Duration
	Atraso time.Duration
	Now    func() time.Time

	// Plano 75 (todos opcionais; sem Dreno/Meta a preferência `dreno` não faz nada).
	Dreno Dreno
	Meta  Meta
	// Avisar escreve uma linha [Podium] nas orquestradoras vivas (por cima do dreno).
	Avisar func(ctx context.Context, texto string)
	// Saude e Voltar: conferência depois da subida (hooks_ok e versão rodando = instalada) e volta ao binário anterior.
	Saude  func() api.Saude
	Voltar func() error
	// EsperaSubida é quanto a conferência pós-subida aguarda os hooks (padrão 60 s); PassoSubida o intervalo (padrão 1 s).
	EsperaSubida time.Duration
	PassoSubida  time.Duration
	// PrazoRollback (padrão 10 min): o rollback é reinício obrigatório: espera só turno em andamento, até esse prazo.
	PrazoRollback time.Duration

	mu       sync.Mutex
	desde    time.Time // desde quando está ocioso (zero = não está)
	proximo  time.Time // dreno: não entra antes disso (teto estourado → +30 min)
	agendado bool      // uma saída já está marcada: o segundo gatilho não marca outra
	rollback bool      // plano 75e: o rollback é dono do dreno até o Sair; o Passo não solta nem reavalia nada
	extras   []Extra
}

// AdicionarExtra registra um ocupante a mais (plano 75, item 5). Chame antes de Rodar.
func (v *Vigia) AdicionarExtra(e Extra) {
	v.mu.Lock()
	v.extras = append(v.extras, e)
	v.mu.Unlock()
}

// estado lê as sessões e soma os ocupantes extras às Ativas.
func (v *Vigia) estado(ctx context.Context) (Estado, error) {
	st, err := v.Estado(ctx)
	if err != nil {
		return st, err
	}
	v.mu.Lock()
	extras := append([]Extra(nil), v.extras...)
	v.mu.Unlock()
	for _, e := range extras {
		if n, _ := e(ctx); n > 0 {
			st.Ativas += n
		}
	}
	return st, nil
}

// ocupadas é quantas sessões impedem o reinício. No dreno quem espera no esperar_filhas não conta.
func ocupadas(st Estado, dreno bool) int {
	if dreno {
		return st.Ativas - st.Esperando
	}
	return st.Ativas
}

func (v *Vigia) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func (v *Vigia) ocioso() time.Duration {
	if v.Ocioso > 0 {
		return v.Ocioso
	}
	return OciosoPadrao
}

// Minutos devolve o tempo de ociosidade em minutos (para GET /v1/status).
func (v *Vigia) Minutos() int { return int(v.ocioso() / time.Minute) }

// Passo é uma checagem (chamada de tempos em tempos por Rodar).
func (v *Vigia) Passo(ctx context.Context) {
	v.mu.Lock()
	emRollback := v.rollback
	v.mu.Unlock()
	if emRollback { // plano 75e: o dreno do rollback vale até o Sair, qualquer que seja a preferência, a versão pendente ou o teto
		return
	}
	if !v.Binario.Pendente() {
		v.zerar()
		v.soltarDreno(ctx, "não há mais versão nova pendente")
		return
	}
	st, err := v.estado(ctx)
	if err != nil {
		log.Printf("podiumd: reinício ocioso: não li as sessões: %v", err)
		return
	}
	if v.Dreno != nil && v.Meta != nil {
		pref, err := v.Motor.Pref(ctx, api.AutoReiniciarOcioso)
		if err != nil {
			log.Printf("podiumd: reinício ocioso: preferência: %v", err)
			return
		}
		if pref == api.AutoDreno {
			v.passoDreno(ctx, st)
			return
		}
		v.soltarDreno(ctx, "a preferência deixou de ser dreno") // o dono mudou a preferência com o dreno ligado
	}
	if st.Ativas > 0 || st.PrecisaVoce > 0 {
		v.zerar()
		return
	}
	v.mu.Lock()
	if v.desde.IsZero() {
		v.desde = v.now()
	}
	espera := v.now().Sub(v.desde)
	v.mu.Unlock()
	if espera < v.ocioso() {
		return
	}
	pref, err := v.Motor.Pref(ctx, api.AutoReiniciarOcioso)
	if err != nil {
		log.Printf("podiumd: reinício ocioso: preferência: %v", err)
		return
	}
	porque := fmt.Sprintf("há um podiumd novo instalado e nenhuma sessão ativa ou esperando você há %d min", int(espera/time.Minute))
	switch pref {
	case api.AutoNunca, api.AutoDreno: // dreno sem Dreno/Meta ligados: não reinicia
		return
	case api.AutoPerguntar:
		if st.Viva == "" { // sem sessão viva não há onde mostrar o cartão; o aviso e o botão em "Para você" cobrem
			return
		}
		porque += ". Aprovar reinicia agora e passa a reiniciar sozinho nessas condições; sessões vivas voltam com resume"
		if _, err := v.Motor.Decidir(ctx, automacao.Pedido{Tipo: api.AutoReiniciarOcioso, Sessao: st.Viva, Alvo: "daemon", Porque: porque}); err != nil {
			log.Printf("podiumd: reinício ocioso: pergunta ao dono: %v", err)
		}
	case api.AutoSempre:
		if st.Viva != "" {
			if err := v.Motor.Registrar(ctx, st.Viva, "", api.AutoReiniciarOcioso, porque); err != nil {
				log.Printf("podiumd: reinício ocioso: registro: %v", err)
			}
		}
		log.Printf("podiumd: reiniciando por ociosidade: %s", porque)
		v.sair(ctx, true, false, nil)
	}
}

func (v *Vigia) zerar() {
	v.mu.Lock()
	v.desde = time.Time{}
	v.mu.Unlock()
}

// sair agenda a saída; na hora de sair confere de novo que nenhuma sessão ficou ativa (turno que começou no intervalo).
// estrito: também exige nenhuma precisa_voce (reinício automático); o manual só barra sessão ativa. dreno: orquestradora no
// esperar_filhas não conta como ativa. antes roda logo antes do encerramento. Duas saídas pedidas juntas (ocioso + botão do dono)
// viram uma só.
func (v *Vigia) sair(ctx context.Context, estrito, dreno bool, antes func()) {
	v.mu.Lock()
	if v.agendado {
		v.mu.Unlock()
		return
	}
	v.agendado = true
	v.mu.Unlock()
	fn := func() {
		st, err := v.estado(context.Background())
		if err != nil || ocupadas(st, dreno) > 0 || (estrito && st.PrecisaVoce > 0) {
			log.Printf("podiumd: reinício cancelado: sessão em turno ou erro ao conferir (%v)", err)
			v.mu.Lock()
			v.agendado = false
			v.mu.Unlock()
			return
		}
		if antes != nil {
			antes()
		}
		v.Sair()
	}
	if v.Atraso < 0 {
		fn()
		return
	}
	d := v.Atraso
	if d == 0 {
		d = 1500 * time.Millisecond
	}
	time.AfterFunc(d, fn)
}

// Aprovado é o Executor do tipo reiniciar_ocioso: o dono aprovou o cartão. Reinicia agora se nenhuma sessão está em turno.
func (v *Vigia) Aprovado(ctx context.Context, _ automacao.Pedido) error {
	st, err := v.estado(ctx)
	if err != nil {
		return err
	}
	if st.Ativas > 0 {
		return fmt.Errorf("há %d sessão(ões) em turno: o reinício fica para quando estiverem ociosas (a preferência já vale)", st.Ativas)
	}
	v.sair(ctx, false, false, nil)
	return nil
}

// Rodar chama Passo a cada intervalo até o contexto acabar.
func (v *Vigia) Rodar(ctx context.Context, intervalo time.Duration) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			v.Passo(ctx)
		}
	}
}

// RegisterRoutes monta GET /v1/status e POST /v1/daemon/restart (só o token mestre: o Guard nega as demais).
func RegisterRoutes(mux *http.ServeMux, v *Vigia, version string) {
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		st, err := v.estado(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler as sessões")
			return
		}
		out := api.DaemonStatus{Version: version, RestartPending: v.Binario.Pendente(), RestartBlocked: st.Ativas > 0, IdleMinutes: v.Minutos()}
		if v.Dreno != nil {
			if ativo, desde, teto, fila := v.Dreno.DrenoInfo(); ativo {
				out.Dreno = &api.DrenoStatus{Desde: desde.UTC().Format(time.RFC3339), TetoEm: teto.UTC().Format(time.RFC3339), Fila: fila}
			}
		}
		api.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("POST /v1/daemon/restart", func(w http.ResponseWriter, r *http.Request) {
		if !v.Binario.Pendente() {
			api.WriteError(w, http.StatusConflict, api.CodeConflict, "não há versão nova instalada para reiniciar")
			return
		}
		st, err := v.estado(r.Context())
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, api.CodeInternal, "não consegui ler as sessões")
			return
		}
		if st.Ativas > 0 {
			api.WriteError(w, http.StatusConflict, api.CodeConflict, "há sessão em turno: reiniciar agora perderia o turno dela")
			return
		}
		log.Printf("podiumd: reinício pedido pelo dono")
		v.sair(r.Context(), false, false, nil)
		api.WriteJSON(w, http.StatusAccepted, api.DaemonRestart{Restarting: true})
	})
}

// ---- plano 75: reinício com dreno ----

func (v *Vigia) metaTime(ctx context.Context, chave string) time.Time {
	raw, err := v.Meta.GetMeta(ctx, chave)
	if err != nil || raw == "" {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, raw)
	return t
}

func (v *Vigia) teto(ctx context.Context) time.Duration {
	if raw, err := v.Meta.GetMeta(ctx, MetaTetoDreno); err == nil {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return TetoDrenoPadrao
}

func (v *Vigia) avisar(ctx context.Context, st Estado, texto string) {
	v.avisarSe(ctx, st, texto, true)
}

// avisarSe: porInput=false só registra para o dono (sem linha [Podium] nas orquestradoras: um Input logo antes do Sair abriria um
// turno que morre, plano 75e).
func (v *Vigia) avisarSe(ctx context.Context, st Estado, texto string, porInput bool) {
	if porInput && v.Avisar != nil {
		v.Avisar(ctx, texto)
	}
	if st.Viva != "" { // "Para você": o registro do motor aparece ao dono
		if err := v.Motor.Registrar(ctx, st.Viva, "", api.AutoReiniciarOcioso, texto); err != nil {
			log.Printf("podiumd: reinício com dreno: registro: %v", err)
		}
	}
}

// soltarDreno desliga o dreno ligado (a versão pendente sumiu ou o dono trocou a preferência) e libera a fila.
func (v *Vigia) soltarDreno(ctx context.Context, motivo string) {
	if v.Dreno == nil {
		return
	}
	if ativo, _, _, _ := v.Dreno.DrenoInfo(); ativo {
		n := v.Dreno.EncerrarDreno(ctx)
		log.Printf("podiumd: dreno encerrado (%s); %d mensagem(ns) liberada(s)", motivo, n)
	}
}

func (v *Vigia) passoDreno(ctx context.Context, st Estado) {
	agora := v.now()
	ativo, _, teto, _ := v.Dreno.DrenoInfo()
	if ativo {
		if ocupadas(st, true) <= 0 && st.PrecisaVoce == 0 {
			v.reiniciarDreno(ctx, st)
			return
		}
		if !agora.Before(teto) { // turno vivo (ou precisa_voce aberto) até o teto: solta a fila e tenta de novo mais tarde
			n := v.Dreno.EncerrarDreno(ctx)
			v.mu.Lock()
			v.proximo = agora.Add(ReesperaDreno)
			v.mu.Unlock()
			v.avisar(ctx, st, fmt.Sprintf("reinício em dreno cancelado: os turnos não terminaram a tempo; %d mensagem(ns) liberada(s); nova tentativa em %d min", n, int(ReesperaDreno/time.Minute)))
		}
		return
	}
	v.mu.Lock()
	adiado := agora.Before(v.proximo)
	v.mu.Unlock()
	if adiado || st.PrecisaVoce > 0 { // nunca entra no dreno com o dono sendo esperado
		return
	}
	if ult := v.metaTime(ctx, metaUltimo); !ult.IsZero() && agora.Sub(ult) < EntreReinicios {
		return
	}
	limite := v.teto(ctx)
	// tudo parado = reinício no mesmo passo: só registro, sem Input (o turno aberto pelo aviso morreria no Sair)
	v.avisarSe(ctx, st, fmt.Sprintf("reinício em dreno: turnos novos esperam (até %d min) para o daemon reiniciar quando os atuais terminarem", int(limite/time.Minute)), ocupadas(st, true) > 0)
	v.Dreno.IniciarDreno(agora, agora.Add(limite))
	if ocupadas(st, true) <= 0 { // já estava tudo parado: não espera o próximo passo
		v.reiniciarDreno(ctx, st)
	}
}

func (v *Vigia) reiniciarDreno(ctx context.Context, st Estado) {
	log.Printf("podiumd: reiniciando depois do dreno (nenhum turno vivo)")
	v.sair(ctx, true, true, func() {
		agora := v.now().UTC().Format(time.RFC3339Nano)
		_ = v.Meta.SetMeta(context.Background(), metaUltimo, agora)
		_ = v.Meta.SetMeta(context.Background(), metaSubida, agora)
	})
}

// PosSubida roda uma vez quando o daemon sobe: se o reinício anterior foi por dreno, confere hooks_ok e versão rodando = instalada.
// Falhou: volta ao binário anterior (Voltar) e sai para o launchd subir o antigo; sem binário anterior, só avisa.
func (v *Vigia) PosSubida(ctx context.Context) {
	if v.Meta == nil {
		return
	}
	if raw, err := v.Meta.GetMeta(ctx, metaSubida); err != nil || raw == "" {
		return
	}
	_ = v.Meta.SetMeta(ctx, metaSubida, "") // um reinício só é conferido uma vez (sem laço de voltar e subir)
	espera, passo := v.EsperaSubida, v.PassoSubida
	if espera <= 0 {
		espera = 60 * time.Second
	}
	if passo <= 0 {
		passo = time.Second
	}
	limite := time.Now().Add(espera) // tempo real: é espera de hooks de verdade, não decisão de calendário
	var sd api.Saude
	for {
		if v.Saude != nil {
			sd = v.Saude()
		} else {
			sd = api.Saude{HooksOK: true}
		}
		if sd.HooksOK && !sd.VersaoDivergente {
			break
		}
		if !time.Now().Before(limite) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(passo):
		}
	}
	st, _ := v.Estado(ctx)
	if sd.HooksOK && !sd.VersaoDivergente {
		_ = v.Meta.SetMeta(ctx, metaRollbacks, "")
		v.avisar(ctx, st, "daemon "+sd.VersaoRodando+" no ar")
		return
	}
	motivo := fmt.Sprintf("hooks_ok=%v, versão divergente=%v", sd.HooksOK, sd.VersaoDivergente)
	n := 0
	if raw, err := v.Meta.GetMeta(ctx, metaRollbacks); err == nil {
		n, _ = strconv.Atoi(raw)
	}
	if v.Voltar == nil {
		v.avisar(ctx, st, "daemon "+sd.VersaoRodando+" subiu com problema ("+motivo+") e não há binário anterior para voltar: veja a saúde do daemon")
		return
	}
	if n >= LimiteRollbacks {
		v.avisar(ctx, st, fmt.Sprintf("daemon %s subiu com problema (%s) e já voltei %d vez(es) ao binário anterior: não volto de novo, veja a saúde do daemon", sd.VersaoRodando, motivo, n))
		return
	}
	if err := v.Voltar(); err != nil {
		v.avisar(ctx, st, "daemon "+sd.VersaoRodando+" subiu com problema ("+motivo+") e não consegui voltar ao binário anterior: "+err.Error())
		return
	}
	_ = v.Meta.SetMeta(ctx, metaRollbacks, strconv.Itoa(n+1))
	log.Printf("podiumd: pós-subida falhou (%s): binário anterior restaurado, saindo quando nenhum turno em andamento restar (prazo %s)", motivo, v.prazoRollback())
	// Rollback é reinício obrigatório (plano 75c): ignora a preferência (inclusive "nunca"), não depende de ociosidade nem do
	// aviso que o próprio daemon dispara (a decisão vem ANTES do aviso e a saída não reconfere) e espera só turno realmente em
	// andamento (orquestradora no esperar_filhas não conta), até o prazo; estourou, sai mesmo assim: o binário atual é o ruim.
	prazo := time.Now().Add(v.prazoRollback())
	v.mu.Lock()
	v.rollback = true // plano 75e: a partir daqui o Passo não mexe no dreno; só o Sair (ou o fim do processo) o encerra
	v.mu.Unlock()
	if v.Dreno != nil { // plano 75d: turno novo espera na fila em vez de abrir para morrer no Sair
		v.Dreno.IniciarDreno(v.now(), v.now().Add(v.prazoRollback()))
	}
	// plano 75f: se o rollback termina sem chegar ao Sair (ctx cancelado, outra saída já agendada), devolve o dreno e o Passo;
	// senão a fila do dono e os turnos novos ficariam retidos para sempre. ctx pode estar cancelado: solta com Background.
	chegouAoSair := false
	defer func() {
		if chegouAoSair {
			return
		}
		v.mu.Lock()
		v.rollback = false
		v.mu.Unlock()
		v.soltarDreno(context.Background(), "rollback terminou sem chegar ao Sair")
	}()
	for {
		cur, err := v.estado(ctx) // com os extras (funcionários rodando)
		if err == nil && ocupadas(cur, true) <= 0 {
			break
		}
		if !time.Now().Before(prazo) {
			log.Printf("podiumd: rollback: prazo esgotado com turno em andamento; saindo mesmo assim")
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(passo):
		}
	}
	v.mu.Lock()
	if v.agendado {
		v.mu.Unlock()
		return
	}
	v.agendado = true
	v.mu.Unlock()
	chegouAoSair = true
	// só registro para o dono, sem Input: um aviso por Input logo antes do Sair abriria um turno que morre (plano 75d)
	if st.Viva != "" {
		if err := v.Motor.Registrar(ctx, st.Viva, "", api.AutoReiniciarOcioso, "daemon "+sd.VersaoRodando+" subiu com problema ("+motivo+"): voltei ao binário anterior e reinicio agora"); err != nil {
			log.Printf("podiumd: rollback: registro: %v", err)
		}
	}
	v.Sair()
}

func (v *Vigia) prazoRollback() time.Duration {
	if v.PrazoRollback > 0 {
		return v.PrazoRollback
	}
	return PrazoRollbackPadrao
}

// VoltarAoAnterior devolve a função Voltar para o executável exe: troca exe por exe+".anterior" (cópia atômica, modo preservado).
func VoltarAoAnterior(exe string) func() error {
	return func() error {
		ant := exe + ".anterior"
		fi, err := os.Stat(ant)
		if err != nil {
			return fmt.Errorf("não há %s", ant)
		}
		b, err := os.ReadFile(ant)
		if err != nil {
			return err
		}
		tmp := exe + ".voltar"
		if err := os.WriteFile(tmp, b, fi.Mode().Perm()); err != nil {
			return err
		}
		return os.Rename(tmp, exe)
	}
}
