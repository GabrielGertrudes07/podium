// Package awake impede o Mac de dormir enquanto há sessão ativa (STACK.md, "Infra"; usa o caffeinate do macOS). Sessão parada ou encerrada não segura o repouso.
package awake

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"
)

// Proc é o processo que segura o repouso (caffeinate). Stop deve ser idempotente. Se o Proc também tem
// `Exited() <-chan struct{}` (como o ProcVivo), o Keeper percebe que ele morreu sozinho e sobe outro.
type Proc interface{ Stop() }

type saida interface{ Exited() <-chan struct{} }

// morreu diz se o processo já saiu sozinho (kill externo, crash). Proc sem Exited nunca é dado como morto.
func morreu(p Proc) bool {
	e, ok := p.(saida)
	if !ok {
		return false
	}
	select {
	case <-e.Exited():
		return true
	default:
		return false
	}
}

// Keeper liga o bloqueio quando Active() > 0 e o solta depois de Grace sem sessão ativa
// (a folga evita ligar e desligar a cada turno curto).
type Keeper struct {
	Active func(context.Context) (int, error)
	Start  func() (Proc, error)
	Grace  time.Duration
	Now    func() time.Time
	// Enabled (plano 217) diz se o ajuste "Manter o Mac acordado com agente trabalhando" está ligado. nil = sempre ligado.
	// Desligado, o Keeper solta o caffeinate na hora (sem a folga) e não sobe outro.
	Enabled func(context.Context) bool

	mu       sync.Mutex
	proc     Proc
	idleFrom time.Time
	lastErr  string
	ativas   int
}

// Repouso é o estado do repouso automático (GET /v1/awake/repouso): Ligado é o ajuste, Rodando é o caffeinate vivo,
// Ativas quantas sessões (e funcionários) o seguram e Erro o último problema ao subir o processo.
type Repouso struct {
	Ligado  bool
	Rodando bool
	Ativas  int
	Erro    string
}

// Estado devolve o estado atual do repouso automático.
func (k *Keeper) Estado(ctx context.Context) Repouso {
	ligado := k.ligado(ctx) // lê o SQLite antes de travar: um GET lento não pode segurar o Tick
	k.mu.Lock()
	defer k.mu.Unlock()
	return Repouso{Ligado: ligado, Rodando: k.proc != nil && !morreu(k.proc), Ativas: k.ativas, Erro: k.lastErr}
}

func (k *Keeper) ligado(ctx context.Context) bool { return k.Enabled == nil || k.Enabled(ctx) }

// Tick avalia uma vez. Erro ao contar mantém o estado atual (nunca desliga nem liga por engano).
func (k *Keeper) Tick(ctx context.Context) {
	n, err := k.Active(ctx)
	if err != nil {
		return
	}
	now := k.now()
	ligado := k.ligado(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.ativas = n
	if !ligado { // ajuste desligado: solta já e não volta a segurar
		k.lastErr = ""
		if k.proc != nil {
			k.proc.Stop()
			k.proc, k.idleFrom = nil, time.Time{}
		}
		return
	}
	// Plano 73: processo que morreu sozinho não pode ficar como "segurando": antes o Keeper achava que o Mac seguia
	// protegido e nunca subia outro, e o Mac dormia com sessão ativa até o daemon reiniciar.
	if k.proc != nil && morreu(k.proc) {
		log.Printf("podiumd: o caffeinate do repouso encerrou sozinho; religo se houver sessão ativa")
		k.proc, k.idleFrom = nil, time.Time{}
	}
	if n > 0 {
		k.idleFrom = time.Time{}
		if k.proc == nil {
			p, err := k.Start()
			if err != nil {
				log.Printf("podiumd: não consegui impedir o repouso: %v", err)
				k.lastErr = "Não consegui subir o caffeinate: " + err.Error()
				return
			}
			k.proc, k.lastErr = p, ""
		}
		return
	}
	if k.proc == nil {
		return
	}
	if k.idleFrom.IsZero() {
		k.idleFrom = now
	}
	if now.Sub(k.idleFrom) >= k.Grace {
		k.proc.Stop()
		k.proc, k.idleFrom = nil, time.Time{}
	}
}

// Holding diz se o bloqueio está ligado (testes e diagnóstico).
func (k *Keeper) Holding() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.proc != nil }

// Close solta o bloqueio ao encerrar o daemon.
func (k *Keeper) Close() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.proc != nil {
		k.proc.Stop()
		k.proc = nil
	}
}

// Run avalia a cada intervalo até o contexto acabar.
func (k *Keeper) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	k.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			k.Close()
			return
		case <-t.C:
			k.Tick(ctx)
		}
	}
}

func (k *Keeper) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// StartCaffeinate sobe `caffeinate -i -w <pid do daemon>`: -i impede o repouso por inatividade e -w faz o
// próprio caffeinate sair se o daemon morrer (nunca fica órfão segurando o Mac acordado).
func StartCaffeinate(daemonPID int) (Proc, error) {
	return iniciar("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(daemonPID)) // mesmo processo vigiado da chave Tela acesa (Exited + Stop que espera sair)
}
