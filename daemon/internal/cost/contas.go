package cost

import (
	"database/sql"
	"path/filepath"
	"sort"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// NoAccount é a chave de "sem conta" (by_account, by_day[].by_account e o filtro ?account=).
const NoAccount = api.CostNoAccount

// acctRoot é uma pasta de transcrições de uma conta cadastrada.
type acctRoot struct{ account, root string }

// syncAccounts lê o mapa conta -> pastas desta passada e, se ele mudou desde a última, recalcula cost_file.account de
// todos os arquivos já conhecidos (sem reler transcrição nenhuma). Sem AccountRootsFn não mexe em nada.
func (c *Collector) syncAccounts() error {
	c.acct = nil
	if c.AccountRootsFn == nil {
		return nil
	}
	var roots []acctRoot
	for id, dirs := range c.AccountRootsFn() {
		for _, d := range dirs {
			if strings.TrimSpace(d) == "" || id == "" {
				continue
			}
			// o coletor lê pelas pastas com link resolvido (uniqDirs): as contas são comparadas do mesmo jeito
			r := filepath.Clean(d)
			if rp, err := filepath.EvalSymlinks(r); err == nil {
				r = rp
			}
			roots = append(roots, acctRoot{id, r})
		}
	}
	// a pasta mais específica vence (conta dentro da pasta de outra); empate de pasta: o id menor, para ser estável
	sort.Slice(roots, func(i, j int) bool {
		if len(roots[i].root) != len(roots[j].root) {
			return len(roots[i].root) > len(roots[j].root)
		}
		if roots[i].root != roots[j].root {
			return roots[i].root < roots[j].root
		}
		return roots[i].account < roots[j].account
	})
	c.acct = roots
	var fp strings.Builder
	for _, r := range roots {
		fp.WriteString(r.account + "\x00" + r.root + "\x01")
	}
	var old string
	err := c.Store.DB.QueryRow(`SELECT v FROM cost_meta WHERE k='account_roots'`).Scan(&old)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && old == fp.String() {
		return nil
	}
	tx, err := c.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT path, account FROM cost_file`)
	if err != nil {
		return err
	}
	type mudanca struct{ path, account string }
	var mud []mudanca
	for rows.Next() {
		var p string
		var a sql.NullString
		if err := rows.Scan(&p, &a); err != nil {
			rows.Close()
			return err
		}
		if novo := c.accountOf(p); novo != a.String {
			mud = append(mud, mudanca{p, novo})
		}
	}
	rows.Close()
	for _, m := range mud {
		if _, err := tx.Exec(`UPDATE cost_file SET account=NULLIF(?,'') WHERE path=?`, m.account, m.path); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO cost_meta(k,v) VALUES ('account_roots',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, fp.String()); err != nil {
		return err
	}
	return tx.Commit()
}

// accountOf devolve a conta dona do arquivo (a pasta mais específica que o contém), ou "" se nenhuma.
// Compara por segmento de caminho: "/x/conta" não pega "/x/conta-2/...".
func (c *Collector) accountOf(path string) string {
	for _, r := range c.acct {
		if path == r.root || strings.HasPrefix(path, r.root+string(filepath.Separator)) {
			return r.account
		}
	}
	return ""
}
