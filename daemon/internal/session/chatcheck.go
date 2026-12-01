package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync"
	"time"
)

var reVersao = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// parseVersao lê "2.1.332 (Claude Code)" e devolve os três números.
func parseVersao(out string) ([3]int, bool) {
	m := reVersao.FindStringSubmatch(out)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := 0; i < 3; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func versaoMenor(a, b [3]int) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// checarVersaoChat confere a saída de `claude --version` contra MinChatClaude.
func checarVersaoChat(out string) error {
	min, _ := parseVersao(MinChatClaude)
	v, ok := parseVersao(out)
	if !ok {
		return &ChatUnsupportedError{Msg: fmt.Sprintf("Não consegui ler a versão do claude (%q). O modo chat precisa da %s ou mais nova.", out, MinChatClaude)}
	}
	if versaoMenor(v, min) {
		return &ChatUnsupportedError{Msg: fmt.Sprintf("O claude instalado é o %d.%d.%d; o modo chat precisa da %s ou mais nova (protocolo de controle do stream-json). Atualize o claude ou use o modo terminal.", v[0], v[1], v[2], MinChatClaude)}
	}
	return nil
}

// ClaudeChatCheck roda `<path> --version` e recusa, com a causa, um claude velho demais para o modo chat. É a checagem
// prévia (antes de subir a sessão); o runner confere de novo as capabilities no `system/init`.
func ClaudeChatCheck(path string) error {
	chave, temChave := chaveDoBinario(path)
	if temChave && checagemOK(chave) {
		return nil
	}
	err := claudeChatCheck(path)
	if err == nil && temChave {
		lembrarChecagem(chave)
	}
	return err
}

// Cache só do SUCESSO, por caminho + tamanho + mtime do binário: atualizar o claude muda a chave e confere de novo; falha (timeout,
// versão velha) não fica gravada. Sem isso cada sessão nova (e cada filha, com o lifeMu preso) pagaria um `claude --version`.
type chaveBinario struct {
	path  string
	size  int64
	mtime int64
}

var (
	checagensMu sync.Mutex
	checagensOK = map[chaveBinario]bool{}
)

func chaveDoBinario(path string) (chaveBinario, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return chaveBinario{}, false
	}
	return chaveBinario{path, fi.Size(), fi.ModTime().UnixNano()}, true
}

func checagemOK(k chaveBinario) bool {
	checagensMu.Lock()
	defer checagensMu.Unlock()
	return checagensOK[k]
}

func lembrarChecagem(k chaveBinario) {
	checagensMu.Lock()
	defer checagensMu.Unlock()
	checagensOK[k] = true
}

func claudeChatCheck(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return &ChatUnsupportedError{Msg: "Não consegui rodar `" + path + " --version` para conferir o modo chat: " + err.Error()}
	}
	return checarVersaoChat(string(out))
}
