package ciclo

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// NomeCoordenacao é o arquivo de registro do esforço, dentro da pasta devolvida por PastaDoEsforco.
const NomeCoordenacao = "COORDENACAO.md"

var muCoordenacao sync.Mutex // confere-e-acrescenta é uma operação só: duas chamadas iguais e simultâneas não duplicam

// Coordenar acrescenta uma linha datada ("- 2006-01-02 15:04Z texto") ao COORDENACAO.md da pasta do esforço. Só acrescenta; a mesma
// linha repetida em seguida (mesmo texto da última linha, qualquer hora) não duplica (novo=false). Não segue link simbólico no
// arquivo (um repositório clonado poderia deixar um no lugar). Texto vazio é erro do chamador: aqui só se escreve.
func Coordenar(dir, texto string, agora time.Time) (path string, novo bool, err error) {
	path = filepath.Join(dir, NomeCoordenacao)
	corpo := "- " + strings.ReplaceAll(texto, "\n", "\n  ") + "\n"
	linha := "- " + agora.UTC().Format("2006-01-02 15:04Z") + " " + strings.ReplaceAll(texto, "\n", "\n  ") + "\n"
	muCoordenacao.Lock()
	defer muCoordenacao.Unlock()
	if b, err := os.ReadFile(path); err == nil {
		ult := string(b)
		if i := strings.LastIndex(strings.TrimSuffix(ult, "\n"), "\n- "); i >= 0 {
			ult = ult[i+1:]
		}
		if p := strings.Index(ult, "Z "); p >= 0 && p < 24 && "- "+ult[p+2:] == corpo {
			return path, false, nil
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return "", false, err
	}
	if _, err := f.WriteString(linha); err != nil {
		f.Close()
		return "", false, err
	}
	if err := f.Close(); err != nil {
		return "", false, err
	}
	return path, true, nil
}

// Eventos da linha fixa do COORDENACAO (plano 67). O lote e o merge são do plano 73, que chama a mesma função.
const (
	EvExecutoraAberta   = "executora_aberta"
	EvPRInformado       = "pr_informado"
	EvRevisaoPublicada  = "revisao_publicada"
	EvPlanoConcluido    = "plano_concluido"
	EvPlanoEspera       = "plano_em_espera"  // plano 190: o plano não abriu, com o motivo
	EvPlanoSemCampos    = "plano_sem_campos" // plano 190: plano antigo (sem Recursos/Depende de) abriu só com aviso
	maxCampoCoordenacao = 400
)

func campoCoordenacao(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "|", "/")), " ")
	if len(s) > maxCampoCoordenacao {
		s = s[:maxCampoCoordenacao]
		for len(s) > 0 && !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
		s += "…"
	}
	return s
}

// LinhaCoordenacao monta a linha no formato fixo "AAAA-MM-DD HH:MMZ | <evento> | <plano> | <detalhe>" (uma linha só: quebra e "|" saem dos campos).
func LinhaCoordenacao(agora time.Time, evento, plano, detalhe string) string {
	return agora.UTC().Format("2006-01-02 15:04Z") + " | " + campoCoordenacao(evento) + " | " + campoCoordenacao(plano) + " | " + campoCoordenacao(detalhe)
}

// RegistrarCoordenacao acrescenta a linha de formato fixo ao COORDENACAO.md da pasta, com a mesma trava e a mesma proteção contra
// link simbólico do Coordenar. A mesma linha (mesmo evento, plano e detalhe) repetida em seguida não duplica (novo=false).
func RegistrarCoordenacao(dir, evento, plano, detalhe string, agora time.Time) (novo bool, err error) {
	path := filepath.Join(dir, NomeCoordenacao)
	linha := LinhaCoordenacao(agora, evento, plano, detalhe)
	corpo := linha[strings.Index(linha, "Z | ")+4:]
	linha += "\n"
	muCoordenacao.Lock()
	defer muCoordenacao.Unlock()
	if b, err := os.ReadFile(path); err == nil {
		ult := strings.TrimSuffix(string(b), "\n")
		if i := strings.LastIndex(ult, "\n"); i >= 0 {
			ult = ult[i+1:]
		}
		if p := strings.Index(ult, "Z | "); p >= 0 && p < 24 && ult[p+4:] == corpo {
			return false, nil
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return false, err
	}
	if _, err := f.WriteString(linha); err != nil {
		f.Close()
		return false, err
	}
	return true, f.Close()
}

// coordenarEvento escreve a linha de formato fixo no COORDENACAO do esforço (o daemon escreve sozinho; falha só vai ao log).
func (s *Service) coordenarEvento(ctx context.Context, effortID, evento string, planoN int, detalhe string) {
	e, err := s.st.GetEffort(ctx, effortID)
	if err != nil {
		return
	}
	mae, err := s.st.GetSession(ctx, e.OrchestratorID)
	if err != nil {
		return
	}
	dir, err := PastaDoEsforco(mae.Folder, s.opt.DataDir, e.Slug)
	if err != nil {
		return
	}
	plano := "-"
	if planoN > 0 {
		plano = fmt.Sprintf("plano %02d", planoN)
	}
	if _, err := RegistrarCoordenacao(dir, evento, plano, detalhe, s.opt.Now()); err != nil {
		log.Printf("podiumd: COORDENACAO de %s: %v", e.Slug, err)
	}
}
