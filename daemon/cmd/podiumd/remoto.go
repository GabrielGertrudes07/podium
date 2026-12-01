package main

import (
	"database/sql"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/push"
	"github.com/GabrielGertrudes07/podium/daemon/internal/remoto"
)

// listaEnv separa uma variável de ambiente por vírgula, sem vazios.
func listaEnv(nome string) []string {
	var out []string
	for _, p := range strings.Split(os.Getenv(nome), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// novoRemoto monta a borda do plano 09: Host permitido, dispositivos, cliente web (PWA) e push.
// PODIUM_ALLOWED_HOSTS (nomes MagicDNS), PODIUM_PUBLIC_URL (prefixo do link de pareamento), PODIUM_WEB_DIR (padrão <data-dir>/web).
// Nada aqui abre porta nova: o daemon continua em 127.0.0.1 e o acesso de fora é o `tailscale serve` (docs/REMOTO.md).
func novoRemoto(dir, token, addr string, db *sql.DB, ps *push.Service) *remoto.Remote {
	bind, _, _ := net.SplitHostPort(addr)
	web := os.Getenv("PODIUM_WEB_DIR")
	if web == "" {
		web = filepath.Join(dir, "web")
	}
	rm := &remoto.Remote{
		Svc:         remoto.NewService(db),
		Master:      token,
		Hosts:       listaEnv("PODIUM_ALLOWED_HOSTS"),
		Bind:        bind,
		PublicURL:   os.Getenv("PODIUM_PUBLIC_URL"),
		Pair:        remoto.NewLimiter(5, time.Minute, nil),
		AddrForLink: addr,
		// Plano 48: <dados>/assetlinks.json é gravado por scripts/gerar-apk.sh; sem o arquivo a rota responde 404.
		AssetLinksFile: filepath.Join(dir, "assetlinks.json"),
	}
	if ps != nil {
		rm.Push = ps
	}
	if fi, err := os.Stat(filepath.Join(web, "index.html")); err == nil && !fi.IsDir() {
		rm.Web = remoto.WebHandler(web)
		log.Printf("podiumd: cliente web (PWA) servido de %s", web)
	}
	return rm
}

func montarRemoto(rm *remoto.Remote) func(mux *http.ServeMux) { return rm.Mount }
