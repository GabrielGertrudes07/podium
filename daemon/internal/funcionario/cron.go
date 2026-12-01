package funcionario

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Agenda é uma expressão cron de 5 campos (minuto hora dia-do-mês mês dia-da-semana) já interpretada.
// Parser próprio, pequeno e coberto por testes de tabela: o daemon só precisa de "próxima ocorrência depois de T num fuso", e uma
// dependência nova (robfig/cron) traria agendador, hooks e relógio que o Service já tem (plano 63, decisão registrada no PR).
type Agenda struct {
	min, hora, dom, mes, dow uint64 // máscaras de bits
	domRestrito, dowRestrito bool
}

type limites struct {
	nome     string
	min, max int
}

var camposCron = [5]limites{{"minuto", 0, 59}, {"hora", 0, 23}, {"dia do mês", 1, 31}, {"mês", 1, 12}, {"dia da semana", 0, 7}}

// ParseCron interpreta "m h dom mes dow". Aceita *, n, a-b, listas (a,b), passos (*/n, a-b/n, a/n); dia da semana 0 e 7 são domingo.
// Dia do mês e dia da semana ambos restritos casam por OU (como o cron clássico).
func ParseCron(expr string) (*Agenda, error) {
	campos := strings.Fields(expr)
	if len(campos) != 5 {
		return nil, fmt.Errorf("agenda %q: precisa de 5 campos (minuto hora dia mês dia-da-semana)", expr)
	}
	var m [5]uint64
	var star [5]bool
	for i, c := range campos {
		v, st, err := parseCampo(c, camposCron[i])
		if err != nil {
			return nil, fmt.Errorf("agenda %q: %w", expr, err)
		}
		m[i], star[i] = v, st
	}
	if m[4]&(1<<7) != 0 { // 7 = domingo
		m[4] |= 1
	}
	return &Agenda{min: m[0], hora: m[1], dom: m[2], mes: m[3], dow: m[4], domRestrito: !star[2], dowRestrito: !star[4]}, nil
}

func parseCampo(c string, l limites) (mask uint64, star bool, err error) {
	if c == "" {
		return 0, false, fmt.Errorf("campo %s vazio", l.nome)
	}
	star = c == "*"
	for _, parte := range strings.Split(c, ",") {
		faixa, passoS, temPasso := strings.Cut(parte, "/")
		passo := 1
		if temPasso {
			p, e := strconv.Atoi(passoS)
			if e != nil || p < 1 {
				return 0, false, fmt.Errorf("passo inválido %q no campo %s", passoS, l.nome)
			}
			passo = p
		}
		lo, hi := l.min, l.max
		switch {
		case faixa == "*":
			if temPasso && l.nome == "dia da semana" {
				hi = 6
			}
		case strings.Contains(faixa, "-"):
			a, b, _ := strings.Cut(faixa, "-")
			var e1, e2 error
			lo, e1 = strconv.Atoi(a)
			hi, e2 = strconv.Atoi(b)
			if e1 != nil || e2 != nil {
				return 0, false, fmt.Errorf("faixa inválida %q no campo %s", faixa, l.nome)
			}
		default:
			n, e := strconv.Atoi(faixa)
			if e != nil {
				return 0, false, fmt.Errorf("valor inválido %q no campo %s", faixa, l.nome)
			}
			lo, hi = n, n
			if temPasso { // "a/n" = de a até o máximo, de n em n
				hi = l.max
			}
		}
		if lo < l.min || hi > l.max || lo > hi {
			return 0, false, fmt.Errorf("valor fora da faixa %d–%d no campo %s", l.min, l.max, l.nome)
		}
		for v := lo; v <= hi; v += passo {
			mask |= 1 << uint(v)
		}
	}
	return mask, star, nil
}

func (a *Agenda) diaCasa(t time.Time) bool {
	if a.mes&(1<<uint(t.Month())) == 0 {
		return false
	}
	d := a.dom&(1<<uint(t.Day())) != 0
	w := a.dow&(1<<uint(t.Weekday())) != 0
	if a.domRestrito && a.dowRestrito {
		return d || w
	}
	return d && w
}

// Proxima devolve a primeira ocorrência estritamente depois de depois, no fuso loc (zero se não houver em 8 anos).
// Horário inexistente na troca de fuso (relógio que pula) é descartado: nunca roda duas vezes nem em hora inventada.
func (a *Agenda) Proxima(depois time.Time, loc *time.Location) time.Time {
	t := depois.In(loc).Truncate(time.Minute).Add(time.Minute)
	y, mo, d := t.Date()
	for i := 0; i < 366*8; i++ {
		dia := time.Date(y, mo, d+i, 0, 0, 0, 0, loc)
		if !a.diaCasa(dia) {
			continue
		}
		for h := 0; h < 24; h++ {
			if a.hora&(1<<uint(h)) == 0 {
				continue
			}
			for mi := 0; mi < 60; mi++ {
				if a.min&(1<<uint(mi)) == 0 {
					continue
				}
				c := time.Date(dia.Year(), dia.Month(), dia.Day(), h, mi, 0, 0, loc)
				if c.Hour() != h || c.Minute() != mi || !c.After(depois) {
					continue
				}
				return c
			}
		}
	}
	return time.Time{}
}
