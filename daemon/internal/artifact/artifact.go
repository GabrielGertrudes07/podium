// Package artifact serve as prévias (artifacts) que o agente grava no chat (plano 67d, §6.4 do plano 67): valida o caminho
// (dentro da pasta da sessão, sem fugir por ".." nem por link simbólico), confere tamanho e tipo (extensão E bytes) e, para
// HTML, embute os arquivos relativos da pasta (imagens, CSS, JS, fontes) como data URI, de modo que o iframe isolado do app
// receba um documento único e nada precise de porta nem de origem nova.
package artifact

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Limites. MaxBytes vale para o arquivo do artifact; os de asset valem para cada arquivo relativo embutido e para o conjunto.
const (
	MaxBytes       = 5 << 20
	MaxAssetBytes  = 2 << 20
	MaxAssetsTotal = 6 << 20
	MaxAssets      = 40
	MaxFalhas      = 200 // referências relativas que não deram (para de tentar: limita o trabalho por pedido)
)

// Erros que o chamador mapeia para HTTP.
var (
	ErrFora         = errors.New("o caminho está fora da pasta da sessão")
	ErrNaoEncontrou = errors.New("o arquivo não existe (ou não é um arquivo comum)")
	ErrGrande       = errors.New("o arquivo passa de 5 MB")
	ErrTipo         = errors.New("o conteúdo não bate com a extensão do arquivo")
	ErrNaoPrevia    = errors.New("a extensão não é de uma prévia (html, md, svg, png, jpg, gif, webp)")
)

// ID é o identificador estável de um artifact: o mesmo caminho dá sempre o mesmo id (o evento `artifact` e a rota usam este).
func ID(path string) string {
	h := sha1.Sum([]byte(path))
	return "art_" + hex.EncodeToString(h[:6])
}

// Tipo devolve o tipo de prévia pela extensão ("" se não é prévia).
func Tipo(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".htm":
		return "html"
	case ".md":
		return "md"
	case ".svg":
		return "svg"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	}
	return ""
}

// DentroDe diz se path está dentro de dir (resolvendo links simbólicos de ambos). Caminho relativo nunca está.
func DentroDe(dir, path string) bool {
	_, ok := resolver(dir, path)
	return ok
}

// resolver devolve o caminho real de path (sem links) se, e só se, ele estiver dentro de dir. Arquivo que não existe
// (EvalSymlinks falha) não passa: quem pede o conteúdo precisa do arquivo de verdade.
func resolver(dir, path string) (string, bool) {
	if dir == "" || path == "" || !filepath.IsAbs(path) || !filepath.IsAbs(dir) {
		return "", false
	}
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	if _, ok := relativo(d, p); !ok {
		return "", false
	}
	return p, true
}

func subcaminho(rel string) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// relativo devolve o caminho de p relativo a d, ambos já sem links simbólicos, se p estiver dentro de d. O texto sozinho não
// basta: no APFS (e em qualquer disco que não diferencia caixa) ".../projetos/exemplo/teste" e ".../Projetos/Exemplo/teste" são a
// mesma pasta, e a pasta da sessão pode ter sido registrada com a caixa errada. Se a comparação por texto falha, sobe pelos
// ancestrais de p e aceita o que for O MESMO diretório de d (os.SameFile: dispositivo + inode). p já veio de EvalSymlinks, então
// os ancestrais não têm link: não abre caminho para fora da pasta.
func relativo(d, p string) (string, bool) {
	if rel, err := filepath.Rel(d, p); err == nil && subcaminho(rel) {
		return rel, true
	}
	di, err := os.Stat(d)
	if err != nil || !di.IsDir() {
		return "", false
	}
	for anc := filepath.Dir(p); ; anc = filepath.Dir(anc) {
		if ai, err := os.Stat(anc); err == nil && os.SameFile(di, ai) {
			rel, err := filepath.Rel(anc, p)
			return rel, err == nil && subcaminho(rel)
		}
		if anc == filepath.Dir(anc) {
			return "", false
		}
	}
}

// Arquivo é o conteúdo validado de um artifact.
type Arquivo struct {
	Tipo  string // html | md | svg | image
	Mime  string
	Nome  string
	Dados []byte
}

// MimeDe: tipo de conteúdo de resposta de cada prévia.
func mimeDe(tipo string, dados []byte) string {
	switch tipo {
	case "html":
		return "text/html; charset=utf-8"
	case "md":
		return "text/markdown; charset=utf-8"
	case "svg":
		return "image/svg+xml"
	}
	return http.DetectContentType(dados)
}

// Abrir lê e valida o artifact: dentro de dir (links resolvidos), arquivo comum, até MaxBytes, tipo pela extensão e pelos bytes.
func Abrir(dir, path string) (*Arquivo, error) {
	tipo := Tipo(path)
	if tipo == "" {
		return nil, ErrNaoPrevia
	}
	real, ok := resolver(dir, path)
	if !ok {
		// Não existe: distingue de "fora" só quando o caminho (lexical) já está dentro da pasta; senão não vaza a existência de nada.
		if _, err := os.Lstat(path); err != nil && filepath.IsAbs(path) && lexicalDentro(dir, path) {
			return nil, ErrNaoEncontrou
		}
		return nil, ErrFora
	}
	dados, err := lerComLimite(dir, real, MaxBytes)
	if err != nil {
		return nil, err
	}
	if err := conferirBytes(tipo, path, dados); err != nil {
		return nil, err
	}
	return &Arquivo{Tipo: tipo, Mime: mimeDe(tipo, dados), Nome: filepath.Base(path), Dados: dados}, nil
}

// ConferirConteudo valida bytes que já estão em memória (versão antiga guardada) contra a extensão de path.
func ConferirConteudo(path string, dados []byte) (*Arquivo, error) {
	tipo := Tipo(path)
	if tipo == "" {
		return nil, ErrNaoPrevia
	}
	if len(dados) > MaxBytes {
		return nil, ErrGrande
	}
	if err := conferirBytes(tipo, path, dados); err != nil {
		return nil, err
	}
	return &Arquivo{Tipo: tipo, Mime: mimeDe(tipo, dados), Nome: filepath.Base(path), Dados: dados}, nil
}

// lerComLimite abre o arquivo real DENTRO de raiz, confere que é comum e lê no máximo limite bytes (limite+1 detecta excesso
// sem ler tudo). A abertura passa por os.OpenInRoot: se alguém trocar o arquivo por um link para fora da pasta entre a
// checagem (resolver) e a leitura, a abertura falha em vez de ler o que está fora (fecha a corrida entre checar e abrir).
func lerComLimite(raiz, real string, limite int64) ([]byte, error) {
	dirReal, err := filepath.EvalSymlinks(raiz)
	if err != nil {
		return nil, ErrNaoEncontrou
	}
	rel, ok := relativo(dirReal, real)
	if !ok {
		return nil, ErrFora
	}
	f, err := os.OpenInRoot(dirReal, rel)
	if err != nil {
		return nil, ErrNaoEncontrou
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNaoEncontrou
	}
	if fi.Size() > limite {
		return nil, ErrGrande
	}
	dados, err := io.ReadAll(io.LimitReader(f, limite+1))
	if err != nil {
		return nil, ErrNaoEncontrou
	}
	if int64(len(dados)) > limite {
		return nil, ErrGrande
	}
	return dados, nil
}

var imagemPorExt = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// conferirBytes: texto precisa ser UTF-8 sem NUL; imagem precisa ter a assinatura do formato da extensão; svg precisa ter <svg.
func conferirBytes(tipo, path string, dados []byte) error {
	switch tipo {
	case "image":
		want := imagemPorExt[strings.ToLower(filepath.Ext(path))]
		if want == "" || http.DetectContentType(dados) != want {
			return ErrTipo
		}
		return nil
	case "html", "md", "svg":
		amostra := dados
		if len(amostra) > 8192 {
			amostra = amostra[:8192]
		}
		if bytes.IndexByte(amostra, 0) >= 0 || !utf8.Valid(dados) {
			return ErrTipo
		}
		if tipo == "svg" && !bytes.Contains(bytes.ToLower(dados), []byte("<svg")) {
			return ErrTipo
		}
		return nil
	}
	return ErrNaoPrevia
}

// lexicalDentro: path (limpo) está sob dir, com ou sem links resolvidos no dir.
func lexicalDentro(dir, path string) bool {
	bases := []string{filepath.Clean(dir)}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		bases = append(bases, d)
	}
	for _, b := range bases {
		rel, err := filepath.Rel(b, filepath.Clean(path))
		if err == nil && subcaminho(rel) {
			return true
		}
	}
	// Caixa diferente do disco: confere o ancestral mais próximo que existe pela identidade do diretório.
	d, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	anc := filepath.Dir(filepath.Clean(path))
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		if anc == filepath.Dir(anc) {
			return false
		}
		anc = filepath.Dir(anc)
	}
	real, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return false
	}
	_, ok := relativo(d, real)
	return ok
}
