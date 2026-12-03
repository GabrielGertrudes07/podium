package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

// Plano 177: o cartão "Agora". O daemon agrega, sem LLM, o que o dono perguntaria com "iai?": por filha a etapa do último reportar_status, os itens
// do plano marcados (x/y), o PR com o estado do CI (eventos ci_verde/ci_falhou do vigia do plano 109) e há quanto tempo está parada. A estimativa
// de quanto falta só existe com histórico (mediana de planos concluídos do mesmo modelo); sem histórico suficiente, sem número.

const (
	agoraMaxFilhas      = 12
	agoraJanelaEncerrou = 24 * time.Hour // filha concluída e encerrada ainda aparece por um dia ("acabou?" tem resposta)
	agoraMaxPlanoBytes  = 64 << 10
	agoraAmostras       = 50
)

// Agora devolve o estado da árvore da sessão id (a mãe e as filhas dela).
func (m *Manager) Agora(ctx context.Context, id string) (api.Agora, error) {
	return m.cartaoAgora(ctx, id, time.Now())
}

func (m *Manager) cartaoAgora(ctx context.Context, id string, agora time.Time) (api.Agora, error) {
	if _, err := m.st.GetSession(ctx, id); err != nil {
		return api.Agora{}, err
	}
	all, err := m.st.ListSessions(ctx)
	if err != nil {
		return api.Agora{}, err
	}
	var filhas []store.Session
	for _, x := range all {
		if x.ParentID == nil || *x.ParentID != id {
			continue
		}
		if x.EndedAt != nil {
			t, err := time.Parse(time.RFC3339, *x.EndedAt)
			if !x.Concluded || err != nil || agora.Sub(t) > agoraJanelaEncerrou {
				continue
			}
		}
		filhas = append(filhas, x)
	}
	sort.SliceStable(filhas, func(i, j int) bool { return filhas[i].CreatedAt < filhas[j].CreatedAt })
	if len(filhas) > agoraMaxFilhas {
		filhas = filhas[len(filhas)-agoraMaxFilhas:]
	}
	out := api.Agora{SessionID: id, GeradoEm: agora.UTC().Format(time.RFC3339), Filhas: []api.AgoraFilha{}}
	porModelo := map[string]*api.AgoraEstimativa{}
	for _, x := range filhas {
		out.Filhas = append(out.Filhas, m.agoraFilha(ctx, x, agora, porModelo))
	}
	return out, nil
}

func (m *Manager) agoraFilha(ctx context.Context, x store.Session, agora time.Time, porModelo map[string]*api.AgoraEstimativa) api.AgoraFilha {
	f := api.AgoraFilha{ID: x.ID, Title: x.Title, Status: x.Status, Concluida: x.Concluded, Encerrada: x.EndedAt != nil}
	fim := agora
	if x.EndedAt != nil {
		if t, err := time.Parse(time.RFC3339, *x.EndedAt); err == nil {
			fim = t
		}
	}
	if t, err := time.Parse(time.RFC3339, x.CreatedAt); err == nil && fim.After(t) {
		f.RodandoSeg = int64(fim.Sub(t).Seconds())
	}
	if x.EndedAt == nil && x.Status == "parada" && x.StoppedAt != "" {
		if t, err := time.Parse(time.RFC3339, x.StoppedAt); err == nil && agora.After(t) {
			f.ParadaHaSeg = int64(agora.Sub(t).Seconds())
		}
	}
	var rel api.ChildReport
	if d, err := m.st.LastReportData(ctx, x.ID); err == nil && d != "" {
		var ev struct {
			Report *api.ChildReport `json:"report"`
		}
		if json.Unmarshal([]byte(d), &ev) == nil && ev.Report != nil {
			rel = *ev.Report
			f.Etapa, f.PR = rel.Etapa, rel.PR
		}
	}
	if es, err := m.st.EffortSessionOf(ctx, x.ID); err == nil && es.PlanN > 0 {
		f.PlanN = es.PlanN
		if pl, err := m.st.EffortPlanoN(ctx, es.EffortID, es.PlanN); err == nil {
			f.ItensFeitos, f.ItensTotal = contarItensDoPlano(pl.Path)
		}
	}
	if n := numeroPR(f.PR); n > 0 {
		f.CI = m.agoraCI(ctx, x.ID, n)
	}
	if x.EndedAt == nil && !x.Concluded {
		est, ok := porModelo[x.Model]
		if !ok {
			d, err := m.st.DuracoesPlanos(ctx, x.Model, agoraAmostras)
			if err == nil {
				est = estimarDuracao(d)
			}
			porModelo[x.Model] = est
		}
		if est != nil {
			e := *est
			if rest := e.MedianaSeg - f.RodandoSeg; f.RodandoSeg <= e.FaixaMaxSeg && rest > 0 {
				e.RestanteSeg = &rest
			}
			f.Estimativa = &e
		}
	}
	return f
}

// agoraCI lê o último veredito do vigia de CI para o PR n da filha ("" = sem veredito ou de outro PR).
func (m *Manager) agoraCI(ctx context.Context, id string, n int) string {
	e, ok, err := m.st.LastEventOfTypes(ctx, id, "ci_verde", "ci_falhou")
	if err != nil || !ok {
		return ""
	}
	var d struct {
		PR int `json:"pr"`
	}
	if json.Unmarshal([]byte(e.Data), &d) != nil || d.PR != n {
		return ""
	}
	if e.Type == "ci_verde" {
		return api.AgoraCIVerde
	}
	return api.AgoraCIFalhou
}

var (
	reSecaoItens = regexp.MustCompile(`(?i)^##\s+Itens\s*$`)
	reItemPlano  = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]`)
)

// itensDoPlano conta os itens "- [ ]" e "- [x]" da seção "## Itens" do markdown do plano.
func itensDoPlano(md string) (feitos, total int) {
	em := false
	for _, l := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		t := strings.TrimRight(l, " \t")
		switch {
		case reSecaoItens.MatchString(t):
			em = true
		case strings.HasPrefix(t, "## "):
			em = false
		case em:
			if mm := reItemPlano.FindStringSubmatch(t); mm != nil {
				total++
				if mm[1] != " " {
					feitos++
				}
			}
		}
	}
	return feitos, total
}

// contarItensDoPlano lê o arquivo do plano (só arquivo regular, sem seguir link simbólico; erro de leitura = 0/0, nunca derruba o cartão).
func contarItensDoPlano(path string) (feitos, total int) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return 0, 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, agoraMaxPlanoBytes))
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, 0
	}
	return itensDoPlano(string(b))
}

// estimarDuracao devolve mediana e faixa (percentis 25 a 75) das durações em segundos, ou nil com menos de api.AgoraBaseMinima amostras.
func estimarDuracao(d []int64) *api.AgoraEstimativa {
	if len(d) < api.AgoraBaseMinima {
		return nil
	}
	s := append([]int64(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	pct := func(p int) int64 { // posto mais próximo
		i := (p*len(s) + 99) / 100
		if i < 1 {
			i = 1
		}
		return s[i-1]
	}
	med := s[len(s)/2]
	if len(s)%2 == 0 {
		med = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	return &api.AgoraEstimativa{MedianaSeg: med, FaixaMinSeg: pct(25), FaixaMaxSeg: pct(75), Base: len(s)}
}
