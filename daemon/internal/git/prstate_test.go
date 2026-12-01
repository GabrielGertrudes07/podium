package git

import (
	"context"
	"testing"
)

// Plano 91.2: PRState devolve o PR da branch e, ao contrário do Inspect, a falha do gh vira erro (não "sem PR").
func TestPRStateDevolveEstadoEErro(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		nome, json, estado string
	}{
		{"OPEN", `{"number":42,"state":"OPEN","url":"u"}`, "aberto"},
		{"MERGED", `{"number":42,"state":"MERGED","url":"u"}`, "mergeado"},
		{"CLOSED", `{"number":42,"state":"CLOSED","url":"u"}`, "fechado"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			repo := newRepo(t)
			run(t, repo, "git", "checkout", "-b", "podium/x")
			s := newSvc(&fakeGH{gh: func(int, []string) (string, error) { return c.json, nil }}, newClock())
			pr, err := s.PRState(ctx, repo)
			if err != nil || pr == nil || pr.Number != 42 || pr.State != c.estado {
				t.Fatalf("pr=%+v err=%v, quer #42 %s", pr, err, c.estado)
			}
		})
	}
	t.Run("gh com erro final", func(t *testing.T) {
		repo := newRepo(t)
		run(t, repo, "git", "checkout", "-b", "podium/x")
		s := newSvc(&fakeGH{gh: func(int, []string) (string, error) {
			return "", &RunError{Name: "gh", Stderr: "HTTP 401", Code: 1, Err: errExit}
		}}, newClock())
		if pr, err := s.PRState(ctx, repo); err == nil || pr != nil {
			t.Fatalf("erro do gh virou pr=%+v err=%v", pr, err)
		}
	})
	t.Run("sem PR", func(t *testing.T) {
		repo := newRepo(t)
		run(t, repo, "git", "checkout", "-b", "podium/x")
		pr, err := semGH().PRState(ctx, repo)
		if pr != nil || err != nil {
			t.Fatalf("sem PR: pr=%+v err=%v", pr, err)
		}
	})
}
