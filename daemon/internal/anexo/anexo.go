// Package anexo guarda no disco do daemon os arquivos que o dono arrasta ou cola no chat (plano 27).
//
// O Claude Code lê imagem e PDF pelo CAMINHO que aparece no prompt. Caminho que o macOS entrega no drop pode ser
// volátil (miniatura flutuante do print: /var/folders/.../TemporaryItems/..., apagada quando a miniatura some) ou nem
// existir (imagem arrastada de uma página). Aqui os BYTES viram uma cópia numa pasta estável do Podium
// (<data-dir>/anexos/<id da sessão>/<data-hora>-<nome saneado>) e é o caminho da cópia que vai para o prompt.
//
// Plano 25: qualquer outro tipo de arquivo (.zip, .csv, .txt...) também vale. Ele NÃO vai para o data-dir: é gravado em
// <pasta da sessão>/.podium/anexos/ (com .gitignore "*", como o .podium/artifacts) e o caminho vai na mensagem; fica lá, sem a
// limpeza de 24 h, porque é a pasta de trabalho do dono e o agente pode precisar do arquivo depois.
//
// Regras de segurança: imagem e PDF reconhecidos pelo conteúdo, nunca pelo nome; no máximo 20 MB; nome saneado (sem barra,
// sem "..", sem espaço nem caractere de shell); pasta 0700 e arquivo 0600; nunca segue link simbólico; e a limpeza apaga o que
// passa de 24 h da cópia no data-dir.
package anexo

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/GabrielGertrudes07/podium/daemon/internal/ciclo"
)

// MaxBytes é o maior anexo aceito.
const MaxBytes int64 = 20 << 20

// Validade é por quanto tempo uma cópia fica no disco.
const Validade = 24 * time.Hour

var (
	ErrTipo   = errors.New("só imagem (PNG, JPEG, GIF, WebP) e PDF podem ser anexados sem a pasta do projeto")
	ErrVazio  = errors.New("o arquivo está vazio")
	ErrGrande = fmt.Errorf("o arquivo passa de %d MB", MaxBytes>>20)
	ErrSessao = errors.New("id de sessão inválido")
	ErrLink   = errors.New("a pasta de anexos não pode ser (nem conter) link simbólico")
	// ErrPastaProjeto: não deu para preparar <pasta da sessão>/.podium/anexos (somente leitura, link simbólico ou pasta que não existe).
	ErrPastaProjeto = errors.New("não consegui gravar em .podium/anexos na pasta da sessão (somente leitura ou link simbólico)")
)

// Salvo descreve a cópia gravada. Tipo é o MIME detectado pelo conteúdo ("application/octet-stream" quando não se sabe).
type Salvo struct {
	Path  string // caminho absoluto da cópia
	Nome  string // nome da cópia (sem a pasta)
	Bytes int64
	Tipo  string // image/png, image/jpeg, image/gif, image/webp, application/pdf ou outro (zip, texto...)
}

// Store grava anexos sob Dir.
type Store struct {
	Dir string
	Now func() time.Time // só testes; padrão time.Now
}

var idOK = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

var tipos = map[string]string{
	"image/png":       ".png",
	"image/jpeg":      ".jpg",
	"image/gif":       ".gif",
	"image/webp":      ".webp",
	"application/pdf": ".pdf",
}

var extConhecidas = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".pdf": true, ".heic": true, ".bmp": true, ".tiff": true}

// nomeSeguro deixa só letras, números, "_", "-" e "." (um ponto de cada vez, nunca no começo nem no fim).
// Espaço (inclusive o espaço fino NNBSP do macOS), aspas, barras e controle viram "-". A extensão do nome dado é
// descartada: quem manda é o tipo detectado.
func nomeSeguro(nome string) string {
	nome = nome[strings.LastIndexAny(nome, `/\`)+1:]
	if ext := strings.ToLower(filepath.Ext(nome)); extConhecidas[ext] {
		nome = nome[:len(nome)-len(ext)]
	}
	var b strings.Builder
	for _, r := range nome {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	s := b.String()
	for _, d := range []string{"--", "..", "-.", ".-"} {
		for strings.Contains(s, d) {
			s = strings.ReplaceAll(s, d, d[:1])
		}
	}
	s = strings.Trim(s, "-.")
	if r := []rune(s); len(r) > 80 {
		s = strings.Trim(string(r[:80]), "-.")
	}
	if s == "" {
		return "anexo"
	}
	return s
}

// dirReal garante que p existe, é pasta de verdade (não link) e tem modo 0700.
func dirReal(p string) error {
	st, err := os.Lstat(p)
	switch {
	case os.IsNotExist(err):
		if err := os.Mkdir(p, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		if st, err = os.Lstat(p); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return ErrLink
	}
	if !st.IsDir() {
		return fmt.Errorf("%s não é pasta", p)
	}
	if st.Mode().Perm() != 0o700 {
		return os.Chmod(p, 0o700)
	}
	return nil
}

// extensaoSegura devolve a extensão do nome dado ("" se não houver ou se tiver caractere estranho): minúscula, até 10 letras ou
// números. Para arquivo que não é imagem nem PDF, quem manda no sufixo é o nome (o conteúdo de um .csv é só texto).
func extensaoSegura(nome string) string {
	nome = nome[strings.LastIndexAny(nome, `/\`)+1:]
	ext := strings.ToLower(filepath.Ext(nome))
	if len(ext) < 2 || len(ext) > 11 {
		return ""
	}
	for _, r := range ext[1:] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	return ext
}

// Save grava imagem ou PDF no data-dir. Outro tipo: ErrTipo (use SaveEm, com a pasta do projeto).
func (s *Store) Save(sessionID, nome string, r io.Reader) (Salvo, error) {
	return s.SaveEm(sessionID, nome, r, "")
}

// SaveEm lê r (no máximo MaxBytes), confere o tipo pelo conteúdo e grava a cópia: imagem e PDF no data-dir; qualquer outro tipo em
// <pastaProjeto>/.podium/anexos (pastaProjeto vazia = ErrTipo).
func (s *Store) SaveEm(sessionID, nome string, r io.Reader, pastaProjeto string) (Salvo, error) {
	if !idOK.MatchString(sessionID) {
		return Salvo{}, ErrSessao
	}
	lim := io.LimitReader(r, MaxBytes+1)
	head := make([]byte, 512)
	n, err := io.ReadFull(lim, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return Salvo{}, err
	}
	head = head[:n]
	if n == 0 {
		return Salvo{}, ErrVazio
	}
	tipo := strings.SplitN(http.DetectContentType(head), ";", 2)[0]
	ext, ok := tipos[tipo]
	var pasta string
	if ok {
		if err := os.MkdirAll(filepath.Dir(s.Dir), 0o700); err != nil {
			return Salvo{}, err
		}
		if err := dirReal(s.Dir); err != nil {
			return Salvo{}, err
		}
		pasta = filepath.Join(s.Dir, sessionID)
		if err := dirReal(pasta); err != nil {
			return Salvo{}, err
		}
	} else {
		if pastaProjeto == "" {
			return Salvo{}, ErrTipo
		}
		p, ok := ciclo.PastaAnexos(pastaProjeto)
		if !ok {
			return Salvo{}, ErrPastaProjeto
		}
		pasta, ext = p, extensaoSegura(nome)
		if ext != "" {
			nome = strings.TrimSuffix(nome, filepath.Ext(nome)) // a extensão volta no fim, já conferida; nomeSeguro só descarta as de imagem
		}
	}

	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	prefixo := now().UTC().Format("20060102-150405.000")
	base := nomeSeguro(nome) + ext
	var f *os.File
	var final string
	for i := 0; i < 1000; i++ { // O_EXCL: nunca sobrescreve nem segue link plantado no lugar
		p := prefixo
		if i > 0 {
			p = fmt.Sprintf("%s-%d", prefixo, i+1)
		}
		final = filepath.Join(pasta, p+"-"+base)
		f, err = os.OpenFile(final, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			return Salvo{}, err
		}
	}
	if f == nil {
		return Salvo{}, fmt.Errorf("não achei nome livre em %s", pasta)
	}
	total, err := f.Write(head)
	if err == nil {
		var m int64
		m, err = io.Copy(f, lim)
		total += int(m)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && int64(total) > MaxBytes {
		err = ErrGrande
	}
	if err != nil {
		_ = os.Remove(final) // nunca deixa cópia parcial
		return Salvo{}, err
	}
	return Salvo{Path: final, Nome: filepath.Base(final), Bytes: int64(total), Tipo: tipo}, nil
}

// Limpar apaga o que está em dir/<sessão>/ e é mais velho que ttl (pela data do próprio arquivo ou link: nunca
// segue link simbólico) e remove as pastas de sessão que ficaram vazias. Devolve quantos arquivos apagou.
func Limpar(dir string, ttl time.Duration, agora time.Time) (int, error) {
	sess, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	corte := agora.Add(-ttl)
	apagados := 0
	for _, d := range sess {
		if !d.IsDir() { // link ou arquivo solto na raiz: não mexe
			continue
		}
		pasta := filepath.Join(dir, d.Name())
		itens, err := os.ReadDir(pasta)
		if err != nil {
			continue
		}
		for _, it := range itens {
			if it.IsDir() {
				continue
			}
			info, err := it.Info() // lstat
			if err != nil || !info.ModTime().Before(corte) {
				continue
			}
			if os.Remove(filepath.Join(pasta, it.Name())) == nil {
				apagados++
			}
		}
		_ = os.Remove(pasta) // só some se estiver vazia
	}
	return apagados, nil
}
