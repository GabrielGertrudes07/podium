package preview

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ouvinte é um socket TCP em LISTEN: dono (PID), endereço e porta.
type ouvinte struct {
	PID   int
	Host  string // "*" = todas as interfaces
	Porta int
}

func (o ouvinte) loopback() bool {
	if o.Host == "localhost" {
		return true
	}
	ip := net.ParseIP(o.Host)
	return ip != nil && ip.IsLoopback()
}

// listarOuvintes lê todos os sockets TCP em LISTEN da máquina visíveis ao usuário (lsof). Erro = não deu para saber.
func listarOuvintes(ctx context.Context) ([]ouvinte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// lsof sai com 1 quando nada casa; sem ouvinte nenhum a saída é vazia e isso não é erro
	out, err := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pn").Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
			return nil, fmt.Errorf("lsof: %w", err)
		}
	}
	return parseLsof(string(out)), nil
}

// parseLsof lê a saída de `lsof -F pn`: linhas "p<pid>" seguidas de "n<endereço>:<porta>" (o "f<fd>" é ignorado).
func parseLsof(saida string) []ouvinte {
	var res []ouvinte
	pid := 0
	for _, l := range strings.Split(saida, "\n") {
		if len(l) < 2 {
			continue
		}
		switch l[0] {
		case 'p':
			pid, _ = strconv.Atoi(l[1:])
		case 'n':
			i := strings.LastIndex(l, ":")
			if i < 0 || pid == 0 {
				continue
			}
			porta, err := strconv.Atoi(l[i+1:])
			if err != nil {
				continue
			}
			host := strings.Trim(l[1:i], "[]")
			res = append(res, ouvinte{PID: pid, Host: host, Porta: porta})
		}
	}
	return res
}

// pidsDoGrupo devolve os PIDs cujo grupo de processos é pgid (o líder e os netos que não trocaram de grupo).
func pidsDoGrupo(ctx context.Context, pgid int) (map[int]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,pgid=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parsePs(string(out), pgid), nil
}

func parsePs(saida string, pgid int) map[int]bool {
	res := map[int]bool{}
	for _, l := range strings.Split(saida, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		g, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil && g == pgid {
			res[pid] = true
		}
	}
	return res
}

// conferirEscuta decide se a prévia pode ser anunciada: (1) nada do grupo do comando ouve fora do loopback (dev server que
// ignora HOST, como o Next.js, ficaria exposto na rede local; o daemon nunca expõe em 0.0.0.0); (2) quem ouve na porta anunciada
// é do grupo do comando (a reserva fecha antes de o filho abrir, e outro processo pode ter pego a porta).
func conferirEscuta(ctx context.Context, pgid, porta int) error {
	grupo, err := pidsDoGrupo(ctx, pgid)
	if err != nil {
		return &FalhaError{Motivo: "não consegui conferir quem ouve na porta " + strconv.Itoa(porta) + " (" + err.Error() + "); a prévia não foi anunciada"}
	}
	ouvintes, err := listarOuvintes(ctx)
	if err != nil {
		return &FalhaError{Motivo: "não consegui conferir em que endereço o servidor ouve (" + err.Error() + "); a prévia não foi anunciada"}
	}
	for _, o := range ouvintes {
		if grupo[o.PID] && !o.loopback() {
			return &FalhaError{Motivo: fmt.Sprintf("o servidor ouviu em %s:%d, exposto na rede; configure-o para %s (derrubei a prévia)", enderecoLegivel(o.Host), o.Porta, Host)}
		}
	}
	doGrupo := false
	for _, o := range ouvintes {
		if o.Porta != porta {
			continue
		}
		if !grupo[o.PID] {
			return &FalhaError{Motivo: fmt.Sprintf("a porta %d foi tomada por outro processo (pid %d), não pelo comando; nada foi anunciado", porta, o.PID)}
		}
		doGrupo = true
	}
	if !doGrupo {
		return &FalhaError{Motivo: fmt.Sprintf("a porta %d foi tomada por outro processo (não é do comando); nada foi anunciado", porta)}
	}
	return nil
}

func enderecoLegivel(h string) string {
	if h == "*" {
		return "0.0.0.0"
	}
	return h
}
