// Package versao (plano 28) diz que código o podiumd está rodando e que código está instalado no disco. Incidente de 30/11: o processo
// do launchd rodava código de 03:10 enquanto o binário instalado era de 14:03, e ninguém percebeu. A identidade é o SHA-256 do
// executável (vale mesmo sem informação de git no build); o rótulo mostra a revisão do git quando o build a trouxe.
package versao

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Identidade de um executável.
type Identidade struct {
	SHA     string // SHA-256 completo em hex ("" se não deu para ler)
	Revisao string // plano 178: SHA completo do commit do git em que o build foi feito ("" se o build não trouxe git); sem o "-dirty"
	Rotulo  string // "cb1ef1f (a1b2c3d4)": revisão do git (+dirty) e 8 primeiros do SHA; só o SHA se o build não trouxe git
}

// Igual diz se dois executáveis são o mesmo código. Sem SHA de um dos lados não dá para afirmar diferença: igual.
func (a Identidade) Igual(b Identidade) bool { return a.SHA == "" || b.SHA == "" || a.SHA == b.SHA }

// De lê a identidade do arquivo em path.
func De(path string) Identidade {
	f, err := os.Open(path)
	if err != nil {
		return Identidade{}
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return Identidade{}
	}
	sha := hex.EncodeToString(h.Sum(nil))
	rev, revCompleta := "", ""
	if bi, err := buildinfo.ReadFile(path); err == nil {
		var dirty bool
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev, revCompleta = s.Value, s.Value
				if len(rev) > 7 {
					rev = rev[:7]
				}
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if rev != "" && dirty {
			rev += "-dirty"
		}
	}
	r := sha[:8]
	if rev != "" {
		r = rev + " (" + sha[:8] + ")"
	}
	return Identidade{SHA: sha, Revisao: revCompleta, Rotulo: r}
}

// Monitor guarda a identidade do processo (lida UMA vez, na subida: o arquivo pode ser trocado depois) e confere a do arquivo no
// disco com cache por mtime+tamanho (o SHA de 25 MB não é recalculado a cada pedido de health).
type Monitor struct {
	Caminho   string
	Rodando   Identidade
	mu        sync.Mutex
	mtime     time.Time
	tamanho   int64
	instalada Identidade
}

// NovoMonitor lê o executável atual (símbolos resolvidos) como a versão que está rodando.
func NovoMonitor() *Monitor {
	exe, err := os.Executable()
	if err != nil {
		return &Monitor{}
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return NovoMonitorDe(exe)
}

// NovoMonitorDe é o mesmo para um caminho dado (testes).
func NovoMonitorDe(caminho string) *Monitor {
	m := &Monitor{Caminho: caminho, Rodando: De(caminho)}
	m.instalada = m.Rodando
	if fi, err := os.Stat(caminho); err == nil {
		m.mtime, m.tamanho = fi.ModTime(), fi.Size()
	}
	return m
}

// Instalada é a identidade do arquivo que está agora em Caminho (a que o próximo início do daemon vai rodar).
func (m *Monitor) Instalada() Identidade {
	if m.Caminho == "" {
		return Identidade{}
	}
	fi, err := os.Stat(m.Caminho)
	if err != nil {
		return Identidade{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if fi.ModTime().Equal(m.mtime) && fi.Size() == m.tamanho {
		return m.instalada
	}
	m.instalada = De(m.Caminho)
	m.mtime, m.tamanho = fi.ModTime(), fi.Size()
	return m.instalada
}
