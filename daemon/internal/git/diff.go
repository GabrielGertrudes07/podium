package git

import (
	"context"
	"path"
	"strconv"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Limites do diff exposto ao app (plano 146): protege o celular e o daemon de diffs enormes.
const (
	MaxArquivosDiff   = 200
	MaxBytesArquivo   = 200 << 10 // acima disso o arquivo vira aviso "grande"
	MaxBytesTotalDiff = 2 << 20   // acima disso os arquivos seguintes viram aviso "limite"
)

// caminhoSecreto diz se o arquivo não pode ter o conteúdo exibido. Mesma lista do perfil somente leitura
// (launcher.ArgsSomenteLeitura: .env*, credenciais, chaves), acrescida de chaves e certificados por extensão.
func caminhoSecreto(p string) bool {
	if strings.ContainsAny(p, "\"\\") {
		return true // caminho que não foi decodificado direito: na dúvida, não exibe
	}
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	base := path.Base(p)
	if strings.HasPrefix(base, ".env") || base == ".netrc" || base == "credentials" || base == "credentials.json" ||
		strings.HasPrefix(base, "id_rsa") || strings.HasPrefix(base, "id_ed25519") || strings.HasPrefix(base, "id_ecdsa") {
		return true
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore", ".jks":
		return true
	}
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case ".ssh", ".aws", ".gnupg", "credenciais":
			return true
		}
	}
	return false
}

// ParseDiff lê a saída de `git diff --no-color` e devolve todos os arquivos, com linhas, aplicando os limites:
// segredo e binário nunca guardam linhas; arquivo acima de maxArq bytes vira "grande"; passado maxTotal bytes de
// conteúdo somado, os arquivos seguintes viram "limite". Só texto, nunca interpreta o conteúdo.
func ParseDiff(raw string, maxArq, maxTotal int) []api.DiffArquivo {
	var out []api.DiffArquivo
	var cur *api.DiffArquivo
	var bytesArq, a, b int
	emHunk := false
	fecha := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}
	omite := func(motivo string) {
		if cur.Omitido == "" {
			cur.Omitido = motivo
		}
		cur.Linhas = nil
	}
	for _, l := range strings.Split(raw, "\n") {
		if !emHunk || strings.HasPrefix(l, "diff --git ") {
			if strings.HasPrefix(l, "diff --git ") {
				fecha()
				emHunk, bytesArq = false, 0
				ca, cb := cabecalhoCaminhos(strings.TrimPrefix(l, "diff --git "))
				cur = &api.DiffArquivo{Status: "modificado", Caminho: cb}
				if ca != cb {
					cur.Antigo = ca
				}
				if caminhoSecreto(cb) || caminhoSecreto(ca) {
					omite("segredo")
				}
				continue
			}
		}
		if cur == nil {
			continue
		}
		if !emHunk {
			switch {
			case strings.HasPrefix(l, "new file mode"):
				cur.Status = "novo"
			case strings.HasPrefix(l, "deleted file mode"):
				cur.Status = "removido"
			case strings.HasPrefix(l, "rename from "):
				cur.Status, cur.Antigo = "renomeado", strings.TrimPrefix(l, "rename from ")
			case strings.HasPrefix(l, "rename to "):
				cur.Caminho = strings.TrimPrefix(l, "rename to ")
				if caminhoSecreto(cur.Caminho) || caminhoSecreto(cur.Antigo) {
					omite("segredo")
				}
			case strings.HasPrefix(l, "Binary files ") || l == "GIT binary patch":
				cur.Binario = true
				cur.Linhas = nil
			case strings.HasPrefix(l, "@@"):
				emHunk = true
			}
			if !emHunk {
				continue
			}
		}
		if strings.HasPrefix(l, "@@") {
			a, b = lerHunk(l)
			if cur.Omitido == "" && !cur.Binario {
				cur.Linhas = append(cur.Linhas, api.DiffLinha{T: "@", Texto: l})
			}
			continue
		}
		if l == "" || (l[0] != '+' && l[0] != '-' && l[0] != ' ') {
			continue // "\ No newline at end of file" e o fim da saída
		}
		t := l[:1]
		if t == "+" {
			cur.Adicoes++
		} else if t == "-" {
			cur.Remocoes++
		}
		dl := api.DiffLinha{T: t, Texto: l[1:]}
		switch t {
		case "+":
			dl.B = b
			b++
		case "-":
			dl.A = a
			a++
		default:
			dl.A, dl.B = a, b
			a++
			b++
		}
		if cur.Omitido != "" || cur.Binario {
			continue // só conta
		}
		bytesArq += len(l) + 1
		if bytesArq > maxArq {
			omite("grande")
			continue
		}
		cur.Linhas = append(cur.Linhas, dl)
	}
	fecha()
	total := 0
	for i := range out {
		n := 0
		for _, l := range out[i].Linhas {
			n += len(l.Texto) + 2
		}
		if total+n > maxTotal {
			out[i].Omitido, out[i].Linhas = "limite", nil
			continue
		}
		total += n
	}
	return out
}

// cabecalhoCaminhos extrai os caminhos de "a/x b/x" do cabeçalho `diff --git`. Cada lado pode vir citado pelo git
// ("a/caf\303\251/x": escapes octais, aspas) ou solto (com espaço, ambíguo: divide no primeiro " b/").
func cabecalhoCaminhos(s string) (antigo, novo string) {
	s = strings.TrimSpace(s)
	var ta, tb string
	if q, err := strconv.QuotedPrefix(s); err == nil {
		ta, tb = q, strings.TrimSpace(s[len(q):])
	} else if i := strings.Index(s, ` "b/`); i >= 0 {
		ta, tb = s[:i], s[i+1:]
	} else if i := strings.Index(s, " b/"); i >= 0 {
		ta, tb = s[:i], s[i+1:]
	} else {
		return s, s
	}
	return strings.TrimPrefix(unquote(ta), "a/"), strings.TrimPrefix(unquote(tb), "b/")
}

func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}

// lerHunk lê "@@ -a,n +b,m @@" e devolve a e b iniciais.
func lerHunk(l string) (a, b int) {
	f := strings.Fields(l)
	if len(f) < 3 {
		return 0, 0
	}
	num := func(s string) int {
		s = strings.TrimLeft(s, "+-")
		if i := strings.IndexByte(s, ','); i >= 0 {
			s = s[:i]
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	return num(f[1]), num(f[2])
}

// Diff devolve o diff da pasta contra a base (merge-base com origin/main), só leitura. Conteúdo de cada arquivo
// só vem se arquivo != ""; a lista geral traz o resumo (contagens) e os avisos.
func (s *Service) Diff(ctx context.Context, dir, arquivo string) (api.DiffSessao, error) {
	res := api.DiffSessao{Arquivos: []api.DiffArquivo{}}
	if _, err := s.gitLocal(ctx, dir, "rev-parse", "--git-dir"); err != nil {
		if isNotRepo(err) {
			return res, ErrNotRepo
		}
		return res, err
	}
	base := "HEAD"
	if ref, _, err := s.resolveBase(ctx, dir); err == nil {
		res.Base = ref
		if mb, err := s.gitLocal(ctx, dir, "merge-base", "HEAD", ref); err == nil && strings.TrimSpace(mb) != "" {
			base = strings.TrimSpace(mb)
		}
	} else {
		res.Base = "HEAD"
	}
	args := []string{"--literal-pathspecs", "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--unified=3", base, "--"}
	if arquivo != "" {
		args = append(args, arquivo)
	}
	raw, err := s.gitLocal(ctx, dir, args...)
	if err != nil {
		return res, err
	}
	todos := ParseDiff(raw, MaxBytesArquivo, MaxBytesTotalDiff)
	res.Total = len(todos)
	if len(todos) > MaxArquivosDiff {
		todos, res.Truncado = todos[:MaxArquivosDiff], true
	}
	for i := range todos {
		if arquivo == "" {
			todos[i].Linhas = nil
		}
	}
	res.Arquivos = append(res.Arquivos, todos...)
	if out, err := s.gitLocal(ctx, dir, "ls-files", "--others", "--exclude-standard"); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if strings.TrimSpace(l) != "" {
				res.NaoRastreados++
			}
		}
	}
	return res, nil
}
