package orchestrator

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// Planos e coordenação em disco (plano 58). Ficam em <pasta da sessão>/.podium/esforcos/<esforço>/NN-plano.md (a pasta .podium nasce com
// um .gitignore "*", então nada entra no repositório do dono sem ele querer); se a pasta do projeto não for gravável, em
// <dados do Podium>/esforcos/<esforço>/. Só arquivos novos: criar_plano nunca sobrescreve e registrar só acrescenta.
const (
	maxPlanoCampo   = 8000
	maxPlanoItens   = 50
	maxPlanoItem    = 500
	maxRegistroByte = 4000
	pastaPodium     = ciclo.PastaPodium
)

// slugEsforco transforma o nome do esforço em um único componente de caminho seguro (a regra mora no pacote ciclo).
func slugEsforco(s string) (string, error) { return ciclo.Slug(s) }

// pastaDaSessao lê a pasta da própria sessão no daemon.
func (s *MCP) pastaDaSessao(ctx context.Context) (string, error) {
	var m struct {
		Folder string `json:"folder"`
	}
	if err := s.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(s.Cfg.Parent), nil, &m, nil); err != nil {
		return "", err
	}
	return m.Folder, nil
}

// pastaDoEsforco devolve (e cria) a pasta dos planos do esforço: no projeto, ou na reserva dos dados do Podium.
func (s *MCP) pastaDoEsforco(ctx context.Context, esforco string) (string, error) {
	folder, _ := s.pastaDaSessao(ctx)
	return ciclo.PastaDoEsforco(folder, s.Cfg.DataDir, esforco)
}

type entradaPlano = ciclo.EntradaPlano

func limpo(s string, max int, campo string) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if len(s) > max {
		return "", fmt.Errorf("%s passa de %d bytes", campo, max)
	}
	return s, nil
}

// adotarEsforco (plano 52) pede ao daemon a linha do esforço (cria ou adota, idempotente) e o registro dos planos da pasta. Um esforço que
// já é de outra orquestradora viva é erro (diz quem é a dona). Falha de outro tipo (daemon anterior ao plano 52, sem a rota) não impede
// o plano em arquivo: a próxima chamada que passa pelo daemon novo adota a pasta.
func (s *MCP) adotarEsforco(ctx context.Context, esforco string) error {
	err := s.do(ctx, http.MethodPost, s.esforcoDaMae(esforco)+"/adopt", map[string]any{}, nil, nil)
	if err != nil && strings.Contains(err.Error(), "já é da orquestradora") {
		return err
	}
	return nil
}

func (s *MCP) criarPlano(ctx context.Context, e entradaPlano, pedidos []int64) (string, error) {
	if slug, err := slugEsforco(e.Esforco); err == nil {
		if err := s.adotarEsforco(ctx, slug); err != nil { // antes de escrever: esforço de outra dona não ganha arquivo
			return "", err
		}
	}
	path, novo, err := s.criarPlanoArq(ctx, e)
	if err != nil {
		return "", err
	}
	_ = s.adotarEsforco(ctx, e.Esforco) // registra o plano recém-escrito (e o plan_n do arquivo) no banco
	extra := s.vincularPedidos(ctx, e.Esforco, path, pedidos)
	if !novo {
		return fmt.Sprintf("plano já existia (idêntico): %s", path) + extra, nil
	}
	return fmt.Sprintf("plano criado: %s\nAbra a executora com criar_sessao plano=%q.", path, path) + extra, nil
}

// vincularPedidos (plano 178) liga os pedidos do dono ao plano recém-criado e devolve o texto a acrescentar à resposta: o aviso do
// daemon quando o plano não tem pedido (não é erro) ou o motivo de um vínculo recusado. Daemon anterior ao plano 178 (sem a rota) ou
// qualquer outra falha não mudam a resposta do criar_plano: o plano em arquivo já está escrito.
func (s *MCP) vincularPedidos(ctx context.Context, esforco, path string, pedidos []int64) string {
	slug, err := slugEsforco(esforco)
	n, ok := ciclo.NumeroDoPlano(filepath.Base(path))
	if err != nil || !ok {
		return ""
	}
	req := api.PedidoVincularRequest{Pedidos: pedidos, Esforco: slug, PlanoN: n}
	var out api.PedidoVincularResponse
	if err := s.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(s.Cfg.Parent)+"/pedidos/vincular", req, &out, nil); err != nil {
		if strings.Contains(err.Error(), "pedido") && len(pedidos) > 0 {
			return "\nATENÇÃO: os pedidos não foram vinculados ao plano: " + err.Error()
		}
		return ""
	}
	if out.Aviso != "" {
		return "\nAVISO: " + out.Aviso
	}
	return ""
}

// criarPlanoArq grava o plano e devolve o caminho; novo=false quando um plano idêntico já existia.
func (s *MCP) criarPlanoArq(ctx context.Context, e entradaPlano) (path string, novo bool, err error) {
	if e.Titulo, err = limpo(e.Titulo, 120, "titulo"); err != nil || e.Titulo == "" {
		return "", false, errors.Join(err, errVazio("titulo"))
	}
	if e.Contexto, err = limpo(e.Contexto, maxPlanoCampo, "contexto"); err != nil || e.Contexto == "" {
		return "", false, errors.Join(err, errVazio("contexto"))
	}
	if e.ProntoQuando, err = limpo(e.ProntoQuando, 2000, "pronto_quando"); err != nil || e.ProntoQuando == "" {
		return "", false, errors.Join(err, errVazio("pronto_quando (critério verificável)"))
	}
	if e.Risco, err = limpo(e.Risco, 2000, "risco"); err != nil {
		return "", false, err
	}
	if len(e.Itens) == 0 || len(e.Itens) > maxPlanoItens {
		return "", false, fmt.Errorf("itens: de 1 a %d", maxPlanoItens)
	}
	for i, it := range e.Itens {
		if it, err = limpo(it, maxPlanoItem, "item"); err != nil || it == "" {
			return "", false, errors.Join(err, errVazio("item"))
		}
		e.Itens[i] = it
	}
	if e.Recursos, err = limparLista(e.Recursos, "recursos"); err != nil {
		return "", false, err
	}
	if e.Arquivos, err = limparLista(e.Arquivos, "arquivos"); err != nil {
		return "", false, err
	}
	for _, d := range e.DependeDe {
		if d < 1 || d > 999 {
			return "", false, fmt.Errorf("depende_de: número de plano fora de 1 a 999: %d", d)
		}
	}
	slug, err := slugEsforco(e.Esforco)
	if err != nil {
		return "", false, err
	}
	e.Esforco = slug
	dir, err := s.pastaDoEsforco(ctx, slug)
	if err != nil {
		return "", false, err
	}
	return ciclo.GravarPlano(dir, e)
}

// limparLista confere uma lista de textos curtos (recursos, arquivos) sem mudar nil (não declarado) em vazio (declarado vazio).
func limparLista(l []string, campo string) ([]string, error) {
	if l == nil {
		return nil, nil
	}
	if len(l) > 30 {
		return nil, fmt.Errorf("%s: no máximo 30 itens", campo)
	}
	out := make([]string, 0, len(l))
	for _, it := range l {
		it, err := limpo(it, 200, campo)
		if err != nil || it == "" || strings.ContainsAny(it, "\n") {
			return nil, fmt.Errorf("%s: cada item é um texto de uma linha com até 200 bytes", campo)
		}
		out = append(out, it)
	}
	return out, nil
}

type errVazio string

func (e errVazio) Error() string { return string(e) + " é obrigatório" }

// registrar acrescenta uma linha datada ao COORDENACAO.md do esforço (só acrescenta; a mesma linha repetida em seguida não duplica).
func (s *MCP) registrar(ctx context.Context, esforco, texto string) (string, error) {
	texto, err := limpo(texto, maxRegistroByte, "texto")
	if err != nil || texto == "" {
		return "", errors.Join(err, errVazio("texto"))
	}
	dir, err := s.pastaDoEsforco(ctx, esforco)
	if err != nil {
		return "", err
	}
	path, novo, err := ciclo.Coordenar(dir, texto, time.Now())
	if err != nil {
		return "", err
	}
	if !novo {
		return "já registrado: " + path, nil
	}
	return "registrado em " + path, nil
}

// validarPlano confere que o caminho do plano é um .md existente dentro da pasta da sessão ou da reserva dos dados (sem symlink que
// escape): a executora recebe só um caminho que o próprio criar_plano pode ter devolvido.
func (s *MCP) validarPlano(plano, folder string) (string, error) {
	if !filepath.IsAbs(plano) || !strings.HasSuffix(plano, ".md") {
		return "", fmt.Errorf("plano deve ser o caminho absoluto de um .md (use o caminho que criar_plano devolveu)")
	}
	real, err := filepath.EvalSymlinks(plano)
	if err != nil {
		return "", fmt.Errorf("plano não encontrado: %s", plano)
	}
	if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("plano não é um arquivo: %s", plano)
	}
	var raizes []string
	if folder != "" {
		raizes = append(raizes, filepath.Join(folder, pastaPodium))
	}
	if s.Cfg.DataDir != "" {
		raizes = append(raizes, filepath.Join(s.Cfg.DataDir, "esforcos"))
	}
	for _, r := range raizes {
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			if rel, err := filepath.Rel(rr, real); err == nil && !strings.HasPrefix(rel, "..") {
				return real, nil
			}
		}
	}
	return "", fmt.Errorf("plano fora das pastas de planos do Podium (%s): crie-o com criar_plano", plano)
}

func promptDoPlano(plano, extra string) string { return ciclo.PromptDoPlano(plano, extra) }

func hashCurto(s string) string { h := sha256.Sum256([]byte(s)); return fmt.Sprintf("%x", h[:6]) }

// planoVinculavel diz se o caminho é de um plano em arquivo de esforço: .../esforcos/<esforço>/NN-*.md. Devolve o esforço e o NN.
func planoVinculavel(path string) (slug string, n int, ok bool) {
	n, ok = ciclo.NumeroDoPlano(path)
	if !ok {
		return "", 0, false
	}
	dir := filepath.Dir(path)
	if filepath.Base(filepath.Dir(dir)) != "esforcos" {
		return "", 0, false
	}
	slug, err := ciclo.Slug(filepath.Base(dir))
	if err != nil || slug != filepath.Base(dir) {
		return "", 0, false
	}
	return slug, n, true
}

// planoEmArquivo (criar_sessao plano=<n> ciclo=<esforço>) resolve o número para o caminho do plano registrado no esforço.
func (s *MCP) planoEmArquivo(ctx context.Context, esforco string, n int) (string, error) {
	if strings.TrimSpace(esforco) == "" {
		return "", fmt.Errorf("plano=<n> exige ciclo=<esforço> (ou passe o caminho que criar_plano devolveu)")
	}
	var ef api.Effort
	if err := s.do(ctx, http.MethodGet, s.esforcoDaMae(esforco), nil, &ef, nil); err != nil {
		return "", err
	}
	for _, p := range ef.Planos {
		if p.N == n {
			return p.Path, nil
		}
	}
	return "", fmt.Errorf("o esforço %q não tem o plano %d em arquivo (estado_esforco lista os planos)", esforco, n)
}
