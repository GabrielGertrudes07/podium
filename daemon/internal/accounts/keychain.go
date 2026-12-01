package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/cost"
)

// securityBin é uma variável só para os testes trocarem por um script.
var securityBin = "/usr/bin/security"

// KeychainService é o nome do item do Keychain onde o Claude Code guarda o login de um config dir:
// o padrão (~/.claude) usa o nome sem sufixo; qualquer outro leva os 8 primeiros hex do SHA-256 do caminho.
func KeychainService(dir string) string {
	if dir == "" {
		return "Claude Code-credentials"
	}
	sum := sha256.Sum256([]byte(dir))
	return "Claude Code-credentials-" + hex.EncodeToString(sum[:])[:8]
}

// ExpandHome troca ~/ pelo home do usuário.
func ExpandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

// KeychainToken devolve a função Token do cost.HTTPFetcher: lê o access token da conta no Keychain
// (só leitura), na hora da consulta. O token nunca é guardado nem entra em log ou erro.
// Plano 72: token vencido (expiresAt no passado, com 1 min de folga) não vai ao provedor (seria 401 certo): devolve
// cost.ErrLoginVencido e pede ao Renovador que o claude da conta renove; a leitura seguinte relê o Keychain.
func (s *Service) KeychainToken() func(ctx context.Context, account string) (string, error) {
	return func(ctx context.Context, account string) (string, error) {
		e, ok := s.Reg.Get(account)
		if !ok || e.provider() != "anthropic" {
			return "", errors.New("conta sem cota consultável")
		}
		dir := ExpandHome(e.ClaudeConfigDir)
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cred, err := lerCredencial(ctx, KeychainService(dir))
		if err != nil {
			return "", err
		}
		if cred.O.ExpiresAt > 0 && !s.now().Add(time.Minute).Before(time.UnixMilli(cred.O.ExpiresAt)) {
			if s.Renovador != nil {
				s.Renovador.Pedir(account, dir, func() {
					if s.Quota != nil {
						if err := s.Quota.Liberar(account); err != nil {
							log.Printf("podiumd: conta %s: liberar a cota depois da renovação: %v", account, err)
						}
					}
				})
			}
			return "", cost.ErrLoginVencido
		}
		return cred.O.AccessToken, nil
	}
}

type credencial struct {
	O struct {
		AccessToken string `json:"accessToken"`
		ExpiresAt   int64  `json:"expiresAt"` // ms desde 1970
	} `json:"claudeAiOauth"`
}

// nomeDeContaDoClaude é o campo "conta" (-a) com que o Claude Code grava o item: o usuário do sistema. Um claude iniciado sem USER no
// ambiente grava outro item do MESMO serviço com a conta "unknown" (só com credenciais de MCP), e `security -s` sem `-a` pode devolvê-lo.
func nomeDeContaDoClaude() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// lerItemDoKeychain lê um item do serviço (acct vazio: o primeiro que o macOS escolher). found=false: nenhum item (exit 44).
func lerItemDoKeychain(ctx context.Context, service, acct string) (cred credencial, found bool, err error) {
	args := []string{"find-generic-password", "-w", "-s", service}
	if acct != "" {
		args = append(args, "-a", acct)
	}
	cmd := exec.CommandContext(ctx, securityBin, args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 { // errSecItemNotFound
			return cred, false, nil
		}
		return cred, false, errors.New("não foi possível ler a credencial no Keychain")
	}
	_ = json.Unmarshal(out, &cred) // item ilegível conta como "sem credencial de acesso" (found=true)
	return cred, true, nil
}

// lerCredencial devolve a credencial de acesso do serviço: primeiro o item do usuário, depois qualquer item que a traga. Plano 80: nunca
// confunde "há item, mas sem token" (ErrLoginIncompleto) com "não há item" (ErrSemLogin).
func lerCredencial(ctx context.Context, service string) (credencial, error) {
	existe := false
	tentativas := []string{nomeDeContaDoClaude(), ""}
	if tentativas[0] == "" {
		tentativas = tentativas[1:]
	}
	for _, acct := range tentativas {
		cred, found, err := lerItemDoKeychain(ctx, service, acct)
		if err != nil {
			return credencial{}, err
		}
		existe = existe || found
		if found && cred.O.AccessToken != "" {
			return cred, nil
		}
	}
	if existe {
		return credencial{}, cost.ErrLoginIncompleto
	}
	return credencial{}, cost.ErrSemLogin
}

// KeychainProbe testa se o item do Keychain da conta é legível (plano 56, botão "Testar acesso" dos Primeiros passos):
// roda o mesmo `security find-generic-password -w` da cota e olha só o exit code; a saída (o segredo) vai para o lixo e
// nunca é lida, guardada nem logada. Devolve api.SetupOK (legível), api.SetupFalta (44: não há login nessa pasta),
// api.SetupNegado (51/128: o macOS recusou) ou api.SetupDesconhecido. ok=false = conta inexistente ou sem Keychain
// (Codex). Só é chamado sob demanda: ler com -w é o que faz o macOS pedir autorização.
func (s *Service) KeychainProbe(ctx context.Context, account string) (estado string, ok bool) {
	e, found := s.Reg.Get(account)
	if !found || e.provider() != api.ProviderAnthropic {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second) // o aviso do macOS espera a pessoa clicar
	defer cancel()
	cmd := exec.CommandContext(ctx, securityBin, "find-generic-password", "-w", "-s", KeychainService(ExpandHome(dirOf(e))))
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil { // Stdout nil: a saída é descartada
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			switch ee.ExitCode() {
			case 44: // errSecItemNotFound
				return api.SetupFalta, true
			case 51, 128: // errSecAuthFailed / usuário negou o acesso
				return api.SetupNegado, true
			}
		}
		return api.SetupDesconhecido, true
	}
	return api.SetupOK, true
}
