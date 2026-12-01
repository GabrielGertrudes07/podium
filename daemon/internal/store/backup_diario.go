package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata" // America/Sao_Paulo mesmo em máquina sem tzdata
)

// ManterDiarios é a retenção padrão do backup diário (decisão do dono de 01/12/2026: 7 cópias).
const ManterDiarios = 7

// reDiario casa só as cópias do backup diário: nenhum outro arquivo de backups/ (os mesa-<UTC>.db das
// migrations, cópias manuais) pode ser podado.
var reDiario = regexp.MustCompile(`^mesa-diario-\d{8}\.db$`)

// Resultado é o que um BackupDiario fez.
type Resultado struct {
	Caminho   string        // cópia do dia ("" se não copiou)
	Criada    bool          // false: já havia a cópia de hoje
	Removidas []string      // cópias antigas apagadas pela retenção
	Copias    int           // quantas mesa-diario-* existem depois
	Duracao   time.Duration // tempo do VACUUM INTO + quick_check
}

// ambienteBackup reúne o que os testes trocam: relógio, espaço livre e checagem da cópia.
type ambienteBackup struct {
	agora       func() time.Time
	espacoLivre func(dir string) (uint64, error)
	quickCheck  func(ctx context.Context, caminho string) error
}

func (s *Store) ambiente() ambienteBackup {
	a := s.backupEnv
	if a.agora == nil {
		a.agora = time.Now
	}
	if a.espacoLivre == nil {
		a.espacoLivre = espacoLivreDe
	}
	if a.quickCheck == nil {
		a.quickCheck = quickCheckArquivo
	}
	return a
}

func fusoSaoPaulo() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("-03", -3*3600) // sem horário de verão desde 2019
}

func espacoLivreDe(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // tipos variam entre darwin e linux
}

// quickCheckArquivo abre a cópia (somente leitura) e roda PRAGMA quick_check nela, não no banco vivo.
func quickCheckArquivo(ctx context.Context, caminho string) error {
	db, err := sql.Open("sqlite", "file:"+caminho+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `PRAGMA quick_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var problemas []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return err
		}
		if l != "ok" {
			problemas = append(problemas, l)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(problemas) > 0 {
		if len(problemas) > 3 {
			problemas = problemas[:3]
		}
		return fmt.Errorf("quick_check da cópia falhou: %s", strings.Join(problemas, "; "))
	}
	return nil
}

func mb(b uint64) uint64 { return (b + (1 << 20) - 1) >> 20 }

// ListaDiarios devolve as cópias mesa-diario-* (nome, mais antiga primeiro) e a data de modificação da mais nova
// (zero se não há nenhuma).
func (s *Store) ListaDiarios() (nomes []string, maisNova time.Time, err error) {
	if s.dir == "" {
		return nil, time.Time{}, fmt.Errorf("banco sem diretório: backup indisponível")
	}
	ents, err := os.ReadDir(filepath.Join(s.dir, "backups"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, time.Time{}, nil
		}
		return nil, time.Time{}, err
	}
	for _, e := range ents {
		if !e.IsDir() && reDiario.MatchString(e.Name()) {
			nomes = append(nomes, e.Name())
		}
	}
	sort.Strings(nomes) // AAAAMMDD: ordem de nome = ordem cronológica
	if len(nomes) > 0 {
		fi, err := os.Stat(filepath.Join(s.dir, "backups", nomes[len(nomes)-1]))
		if err != nil {
			return nil, time.Time{}, err
		}
		maisNova = fi.ModTime()
	}
	return nomes, maisNova, nil
}

// BackupDiario grava backups/mesa-diario-AAAAMMDD.db (data de São Paulo) com VACUUM INTO, confere a cópia com
// PRAGMA quick_check (apaga se falhar) e poda os mesa-diario-* mais antigos, mantendo `manter` (<=0: 7).
// Exige espaço livre ≥ 2× o tamanho do mesa.db. Duas chamadas no mesmo dia geram uma cópia só.
// Só toca em mesa-diario-*: os backups de migration (mesa-<UTC>.db) nunca são apagados.
func (s *Store) BackupDiario(ctx context.Context, manter int) (Resultado, error) {
	var r Resultado
	if s.dir == "" {
		return r, fmt.Errorf("banco sem diretório: backup indisponível")
	}
	if manter <= 0 {
		manter = ManterDiarios
	}
	env := s.ambiente()
	bdir := filepath.Join(s.dir, "backups")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return r, err
	}
	dst := filepath.Join(bdir, "mesa-diario-"+env.agora().In(fusoSaoPaulo()).Format("20060102")+".db")
	if _, err := os.Stat(dst); err == nil { // já há a cópia de hoje
		r.Caminho = dst
		return s.podaDiarios(r, manter)
	}

	fi, err := os.Stat(filepath.Join(s.dir, "mesa.db"))
	if err != nil {
		return r, err
	}
	livre, err := env.espacoLivre(bdir)
	if err != nil {
		return r, fmt.Errorf("espaço livre de %s: %w", bdir, err)
	}
	tam := uint64(fi.Size())
	if w, err := os.Stat(filepath.Join(s.dir, "mesa.db-wal")); err == nil { // o que ainda não foi para o arquivo principal também entra na cópia
		tam += uint64(w.Size())
	}
	if precisa := tam * 2; livre < precisa {
		return r, fmt.Errorf("sem espaço para o backup diário: %d MB livres, preciso de %d MB", livre>>20, mb(precisa))
	}

	tmp := dst + ".tmp" // não casa com reDiario: nunca é contado nem confundido com uma cópia pronta
	_ = os.Remove(tmp)
	ini := time.Now()
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO `+quote(tmp)); err != nil {
		_ = os.Remove(tmp)
		return r, fmt.Errorf("copiar o banco: %w", err)
	}
	if err := env.quickCheck(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return r, fmt.Errorf("cópia do backup diário apagada: %w", err)
	}
	r.Duracao = time.Since(ini)
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return r, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return r, err
	}
	r.Caminho, r.Criada = dst, true
	return s.podaDiarios(r, manter)
}

func (s *Store) podaDiarios(r Resultado, manter int) (Resultado, error) {
	nomes, _, err := s.ListaDiarios()
	if err != nil {
		return r, err
	}
	for len(nomes) > manter {
		velho := filepath.Join(s.dir, "backups", nomes[0])
		if err := os.Remove(velho); err != nil {
			return r, fmt.Errorf("podar %s: %w", nomes[0], err)
		}
		r.Removidas = append(r.Removidas, velho)
		nomes = nomes[1:]
	}
	r.Copias = len(nomes)
	return r, nil
}
