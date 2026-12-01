package ciclo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PastaPodium é a pasta que o Podium cria dentro do projeto para o que ele escreve (planos, estado, coordenação). Nasce com um
// .gitignore "*": nada disso entra no repositório do dono sem ele querer.
const PastaPodium = ".podium"

var semAcento = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i",
	"î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")

// Slug transforma o nome do esforço em um único componente de caminho seguro: minúsculas, [a-z0-9-], sem "..", sem "/".
func Slug(s string) (string, error) {
	s = semAcento.Replace(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	trace := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			trace = false
		} else if !trace && b.Len() > 0 {
			b.WriteByte('-')
			trace = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "", fmt.Errorf("esforco é obrigatório (letras e números)")
	}
	if len(out) > 60 {
		out = strings.Trim(out[:60], "-")
	}
	return out, nil
}

func gravavel(dir string) bool {
	f, err := os.CreateTemp(dir, ".podium-teste-*")
	if err != nil {
		return false
	}
	n := f.Name()
	f.Close()
	os.Remove(n)
	return true
}

// garantirGitignore cria o .gitignore "*" da pasta .podium só se não existir (O_EXCL: nunca trunca nem segue um link que um
// repositório clonado tenha deixado no lugar) e só se .podium for uma pasta de verdade, não um link.
func garantirGitignore(raiz string) {
	if st, err := os.Lstat(raiz); err != nil || !st.IsDir() {
		return
	}
	f, err := os.OpenFile(filepath.Join(raiz, ".gitignore"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString("*\n")
	_ = f.Close()
}

// PastaDoEsforco devolve (e cria) a pasta do esforço: <pasta do projeto>/.podium/esforcos/<slug>, ou, se a pasta do projeto não
// for gravável, <dados do Podium>/esforcos/<slug>. É a única pasta onde a planejadora (só leitura) pode escrever, e onde ficam os
// planos, a coordenação e o estado das sessões ao rotacionar.
func PastaDoEsforco(folder, dataDir, slug string) (string, error) {
	slug, err := Slug(slug)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(folder) {
		if st, err := os.Stat(folder); err == nil && st.IsDir() && gravavel(folder) {
			raiz := filepath.Join(folder, PastaPodium)
			dir := filepath.Join(raiz, "esforcos", slug)
			if err := os.MkdirAll(dir, 0o755); err == nil {
				garantirGitignore(raiz)
				return dir, nil
			}
		}
	}
	if dataDir == "" {
		return "", fmt.Errorf("sem pasta gravável para o esforço (a pasta da sessão não aceita escrita e o Podium não informou a pasta de dados)")
	}
	dir := filepath.Join(dataDir, "esforcos", slug)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("pasta do esforço: %w", err)
	}
	return dir, nil
}

// PastaArtifacts é onde o agente do chat grava prévias (HTML, SVG...) para o Podium abrir no painel. Garante a pasta e o
// .gitignore "*" de .podium (sem mexer no .gitignore do projeto); devolve false se não deu (pasta somente leitura, link...).
func PastaArtifacts(folder string) bool {
	raiz := filepath.Join(folder, PastaPodium)
	if st, err := os.Lstat(raiz); err == nil && !st.IsDir() {
		return false
	}
	if err := os.MkdirAll(filepath.Join(raiz, "artifacts"), 0o755); err != nil {
		return false
	}
	garantirGitignore(raiz)
	return true
}

// PastaAnexos (plano 25) é onde ficam, dentro da pasta do projeto, os arquivos que o dono anexou e que não são imagem nem PDF
// (.zip, .csv, .txt...): <pasta>/.podium/anexos. O agente lê pelo caminho que vai na mensagem. Garante a pasta (0700) e o .gitignore "*"
// de .podium; devolve o caminho e false se não deu (pasta somente leitura, .podium ou anexos sendo link simbólico ou arquivo).
func PastaAnexos(folder string) (string, bool) {
	if !filepath.IsAbs(folder) {
		return "", false
	}
	raiz := filepath.Join(folder, PastaPodium)
	if st, err := os.Lstat(raiz); err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
		return "", false
	}
	dir := filepath.Join(raiz, "anexos")
	if st, err := os.Lstat(dir); err == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
		return "", false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false
	}
	garantirGitignore(raiz)
	return dir, true
}
