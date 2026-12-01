package session

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/artifact"
)

// Detecção de artifact do chat (plano 67a, §6.4 do plano 67): o agente gravou um arquivo de prévia dentro da pasta da sessão.
// O daemon decide o size_class; o app só pode promover de inline para painel.

const (
	artImagemMax = 2 << 20
	artSVGMax    = 20 << 10
	artMDLinhas  = 60
	artMDMax     = 6 << 10
	artHTMLLinha = 150
	artHTMLMax   = 12 << 10
	artLerMax    = 256 << 10 // para contar linhas e procurar script basta o começo
)

var reScriptExterno = regexp.MustCompile(`(?i)<script[^>]+src\s*=\s*["']?\s*(?:https?:)?//`)

// artifactTipo devolve o tipo de prévia pela extensão ("" se não é prévia).
func artifactTipo(path string) string {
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

// artifactClasse aplica o critério de tamanho: "inline" ou "panel".
func artifactClasse(tipo string, bytesTotal int64, amostra []byte) string {
	linhas := bytes.Count(amostra, []byte("\n")) + 1
	switch tipo {
	case "image":
		if bytesTotal <= artImagemMax {
			return api.ArtifactInline
		}
	case "svg":
		if bytesTotal <= artSVGMax {
			return api.ArtifactInline
		}
	case "md":
		if linhas <= artMDLinhas && bytesTotal <= artMDMax {
			return api.ArtifactInline
		}
	case "html":
		if linhas <= artHTMLLinha && bytesTotal <= artHTMLMax && !reScriptExterno.Match(amostra) {
			return api.ArtifactInline
		}
	}
	return api.ArtifactPanel
}

// dentroDaPasta diz se path está dentro de dir: links resolvidos e caixa do disco tolerada (plano 89); lógica única em artifact.
func dentroDaPasta(dir, path string) bool {
	return artifact.DentroDe(dir, path)
}

// naPastaDeArtifacts diz se path está em .podium/artifacts/ (a pasta da instrução do agente, launcher.InstrucaoArtifact).
func naPastaDeArtifacts(path string) bool {
	return strings.Contains(filepath.ToSlash(path), "/.podium/artifacts/")
}

type artEstado struct {
	id      string
	version int
	panel   bool
	visto   artSnap // tamanho e hora do arquivo na última vez que virou evento (plano 27: não emitir a mesma gravação duas vezes)
}

// artifactEvento monta o evento de artifact de um arquivo gravado, ou nil se não é prévia, está fora da pasta da sessão ou
// sumiu. est guarda versão e "já foi ao painel" por caminho (o chamador guarda o lock).
func artifactEvento(dir, path string, est map[string]*artEstado) *api.ChatArtifactEvent {
	tipo := artifactTipo(path)
	if tipo == "" || !dentroDaPasta(dir, path) {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	var amostra []byte
	if tipo != "image" {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		buf := make([]byte, artLerMax)
		n, _ := f.Read(buf)
		amostra = buf[:n]
	}
	classe := artifactClasse(tipo, fi.Size(), amostra)
	if naPastaDeArtifacts(path) {
		classe = api.ArtifactPanel // plano 27: gravado de propósito onde a instrução manda; o painel é onde o dono espera ver
	}
	a := est[path]
	if a == nil {
		a = &artEstado{id: artifact.ID(path)}
		est[path] = a
	}
	a.version++
	a.visto = artSnap{mtime: fi.ModTime(), size: fi.Size()}
	if classe == api.ArtifactPanel {
		a.panel = true
	}
	if a.panel {
		classe = api.ArtifactPanel
	}
	return &api.ChatArtifactEvent{ID: a.id, Path: path, Title: filepath.Base(path), Type: tipo, Version: a.version, SizeClass: classe, Bytes: fi.Size()}
}

// artSnap é o que a pasta de artifacts tinha de cada arquivo na última conferência.
type artSnap struct {
	mtime time.Time
	size  int64
}

// instantaneoArtifacts lê .podium/artifacts/ da sessão (só arquivos de prévia, sem descer em subpastas) e devolve, por caminho REAL
// (links resolvidos: é como o claude enxerga a pasta e como o id do artifact nasce), o tamanho e a hora de cada um.
func instantaneoArtifacts(dir string) map[string]artSnap {
	if dir == "" {
		return nil
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	pasta := filepath.Join(real, ".podium", "artifacts")
	ents, err := os.ReadDir(pasta)
	if err != nil {
		return nil
	}
	out := map[string]artSnap{}
	for _, e := range ents {
		p := filepath.Join(pasta, e.Name())
		if artifactTipo(p) == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			out[p] = artSnap{mtime: fi.ModTime(), size: fi.Size()}
		}
	}
	return out
}

// arquivosMudados devolve (em ordem) os caminhos novos ou alterados de agora em relação a antes.
func arquivosMudados(antes, agora map[string]artSnap) []string {
	var out []string
	for p, n := range agora {
		if a, ok := antes[p]; !ok || !a.mtime.Equal(n.mtime) || a.size != n.size {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// chaveDeEstado acha em est o caminho que já representa o mesmo arquivo (o agente pode ter dito /tmp/x e o disco ser /private/tmp/x),
// para a versão subir em vez de nascer um segundo artifact; sem nenhum, vale o caminho real.
func chaveDeEstado(est map[string]*artEstado, real string) string {
	if _, ok := est[real]; ok {
		return real
	}
	for k := range est {
		if r, err := filepath.EvalSymlinks(k); err == nil && r == real {
			return k
		}
	}
	return real
}
