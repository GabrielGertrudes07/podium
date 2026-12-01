package main

import (
	"context"
	"net/http"
	"sync"

	"github.com/GabrielGertrudes07/podium/daemon/internal/accounts"
	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/automacao"
	"github.com/GabrielGertrudes07/podium/daemon/internal/awake"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
	"github.com/GabrielGertrudes07/podium/daemon/internal/credencial"
	"github.com/GabrielGertrudes07/podium/daemon/internal/funcionario"
	"github.com/GabrielGertrudes07/podium/daemon/internal/orchestrator"
	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
	"github.com/GabrielGertrudes07/podium/daemon/internal/queue"
	"github.com/GabrielGertrudes07/podium/daemon/internal/reinicio"
	"github.com/GabrielGertrudes07/podium/daemon/internal/session"
	"github.com/GabrielGertrudes07/podium/daemon/internal/setup"
)

// Fiação por pacote (plano 74): o main.go só monta as dependências e entrega estas listas; quem cria rota ou serviço
// novo mexe aqui (uma linha por item), não no runDaemon.

// Montador registra as rotas de um pacote no mux. A ordem da lista é a de registro de hoje.
type Montador func(mux *http.ServeMux)

// Servico é um laço em segundo plano do daemon. Aguardar: a parada espera o Run voltar (scripts de funcionário
// precisam morrer antes do daemon sair); os demais só recebem o cancelamento do contexto.
type Servico struct {
	Nome     string
	Run      func(ctx context.Context)
	Aguardar bool
}

// iniciarServicos sobe cada serviço numa goroutine, na ordem da lista, e devolve a função de espera dos marcados Aguardar.
// Chamada só DEPOIS da trava de instância (runDaemon a toma na primeira linha).
func iniciarServicos(ctx context.Context, lista []Servico, iniciou func(nome string)) (esperar func()) {
	var wg sync.WaitGroup
	for _, s := range lista {
		if iniciou != nil {
			iniciou(s.Nome)
		}
		if s.Aguardar {
			wg.Add(1)
			go func() { defer wg.Done(); s.Run(ctx) }()
			continue
		}
		go s.Run(ctx)
	}
	return wg.Wait
}

// depsRotas são as dependências que os pacotes com rotas precisam.
type depsRotas struct {
	cus      interface{ Mount(*http.ServeMux) }
	funcSvc  *funcionario.Service
	tela     *awake.Tela
	mgr      *session.Manager
	vigia    *reinicio.Vigia
	autoSvc  *automacao.Service
	cicloSvc *ciclo.Service
	accSvc   *accounts.Service
	fila     *queue.Service
	pushSvc  *push.Service
	addr     string
	credsDir string
}

// montadoresExtra é o MountExtra do servidor (ordem preservada).
func montadoresExtra(d depsRotas) []Montador {
	return []Montador{
		d.cus.Mount,
		func(m *http.ServeMux) { funcionario.RegisterRoutes(m, d.funcSvc) }, // plano 65: /v1/funcionarios*
		func(m *http.ServeMux) { awake.RegisterRoutes(m, d.tela) },
		func(m *http.ServeMux) { session.RegisterAutoResumeRoutes(m, d.mgr) },
		func(m *http.ServeMux) { session.RegisterAutoOrchestrationRoutes(m, d.mgr) },
		func(m *http.ServeMux) { session.RegisterPastaExternaRoutes(m, d.mgr) },                    // plano 99 (só o token mestre)
		func(m *http.ServeMux) { reinicio.RegisterRoutes(m, d.vigia, api.Version) },                // plano 93 (só o token mestre)
		func(m *http.ServeMux) { automacao.RegisterRoutes(m, d.autoSvc) },                          // plano 91.1 (só o token mestre)
		func(m *http.ServeMux) { session.RegisterConsumoRoutes(m, d.mgr, orchestrator.ScopeFrom) }, // plano 59A
		func(m *http.ServeMux) { ciclo.RegisterRoutes(m, d.cicloSvc, orchestrator.ScopeFrom) },     // plano 59B
		func(m *http.ServeMux) {
			setup.RegisterRoutes(m, &setup.Diagnostico{Contas: d.accSvc, Addr: d.addr, Version: api.Version}) // plano 56
		},
	}
}

// montadoresFila é o MountQueue do servidor (ordem preservada).
func montadoresFila(d depsRotas) []Montador {
	return []Montador{
		func(m *http.ServeMux) { queue.RegisterRoutes(m, d.fila) },
		func(m *http.ServeMux) { queue.RegisterPushActionRoutes(m, d.fila, d.pushSvc) }, // plano 105: público na borda, só com o token de ação
		func(m *http.ServeMux) { queue.RegisterRequestRoutes(m, d.fila, orchestrator.ScopeFrom) },
		func(m *http.ServeMux) { // segredos no Podium: pedido de credencial e gravação em ~/.config/credenciais
			credencial.RegisterRoutes(m, &credencial.Cofre{Dir: d.credsDir}, d.fila, orchestrator.ScopeFrom)
		},
		func(m *http.ServeMux) { queue.RegisterMotherRoutes(m, d.fila, orchestrator.ScopeFrom, d.mgr) }, // plano 57 (F)
	}
}

// montar junta a lista num único Mount para o server.Options.
func montar(lista []Montador) func(*http.ServeMux) {
	return func(mux *http.ServeMux) {
		for _, m := range lista {
			m(mux)
		}
	}
}
