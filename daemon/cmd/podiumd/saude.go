package main

import (
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/hook"
	"github.com/GabrielGertrudes07/podium/daemon/internal/versao"
)

// montarSaude (plano 28) junta o canal de hooks e a versão no corpo de GET /v1/health.
// avisos é quem sabe dos avisos retidos e dos hooks silenciosos (o session.Manager; nil = nenhum).
type fonteAvisos interface {
	AvisosRetidos() []api.AvisoRetido
	HooksSilenciosos(limite time.Duration) bool
}

// limiteHookSilencioso: sessão ativa e produzindo saída sem nenhum hook há tanto tempo = hooks não chegam mesmo com o socket de pé.
const limiteHookSilencioso = 10 * time.Minute

func montarSaude(h hook.Saude, m *versao.Monitor, iniciadoEm time.Time, av fonteAvisos, bk api.BackupSaude) api.Saude {
	out := api.Saude{Status: "ok", HooksOK: h.OK, SocketReparos: h.Reparos, IniciadoEm: iniciadoEm.Format(time.RFC3339), Backup: bk}
	if !h.UltimoHookEm.IsZero() {
		t := h.UltimoHookEm.UTC().Format(time.RFC3339)
		out.UltimoHookEm = &t
	}
	out.AvisosRetidos = []api.AvisoRetido{}
	if av != nil {
		if r := av.AvisosRetidos(); r != nil {
			out.AvisosRetidos = r
		}
		out.HooksSilenciosos = av.HooksSilenciosos(limiteHookSilencioso)
	}
	inst := m.Instalada()
	out.VersaoRodando, out.VersaoInstalada = m.Rodando.Rotulo, inst.Rotulo
	out.VersaoDivergente = !m.Rodando.Igual(inst)
	return out
}
