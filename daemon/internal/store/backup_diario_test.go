package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func abreComDados(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.db.Exec(`CREATE TABLE bk_teste(id INTEGER PRIMARY KEY, v BLOB)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if _, err := s.db.Exec(`INSERT INTO bk_teste(v) VALUES (zeroblob(2048))`); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func nomesEm(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func relogioEm(t time.Time) func() time.Time { return func() time.Time { return t } }

// (a) 9 dias de relógio falso geram exatamente 7 mesa-diario-*; o backup de migration e outros arquivos sobrevivem.
func TestBackupDiarioRetem7EPreservaOutrosArquivos(t *testing.T) {
	s := abreComDados(t)
	bdir := filepath.Join(s.dir, "backups")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Mais antigos que qualquer diário: se a poda confundisse nomes, seriam os primeiros a cair.
	intocaveis := []string{"mesa-20200101-000000.000.db", "mesa-20200101-000000.000-2.db", "mesa-diario-manual.db", "mesa-diario-20200101.db.bak", "anotacao.txt"}
	for _, n := range intocaveis {
		if err := os.WriteFile(filepath.Join(bdir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	var ultimo Resultado
	for d := 0; d < 9; d++ {
		s.backupEnv.agora = relogioEm(base.AddDate(0, 0, d))
		r, err := s.BackupDiario(context.Background(), 7)
		if err != nil {
			t.Fatalf("dia %d: %v", d, err)
		}
		if !r.Criada {
			t.Fatalf("dia %d: não criou cópia", d)
		}
		ultimo = r
	}
	want := []string{
		"mesa-diario-20261203.db", "mesa-diario-20261204.db", "mesa-diario-20261205.db", "mesa-diario-20261206.db",
		"mesa-diario-20261207.db", "mesa-diario-20261208.db", "mesa-diario-20261209.db",
	}
	want = append(want, intocaveis...)
	sort.Strings(want)
	got := nomesEm(t, bdir)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("backups/ =\n%v\nquero\n%v", got, want)
	}
	if ultimo.Copias != 7 || len(ultimo.Removidas) != 1 {
		t.Fatalf("resultado do dia 9: %+v", ultimo)
	}
}

// (b) escrita concorrente durante o VACUUM INTO não falha e termina no prazo.
func TestBackupDiarioComEscritaConcorrente(t *testing.T) {
	s := abreComDados(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	parar := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errsEscrita []error
	var inseridas int
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-parar:
				return
			default:
			}
			if _, err := s.db.ExecContext(ctx, `INSERT INTO bk_teste(v) VALUES (zeroblob(2048))`); err != nil {
				mu.Lock()
				errsEscrita = append(errsEscrita, err)
				mu.Unlock()
				return
			}
			mu.Lock()
			inseridas++
			mu.Unlock()
		}
	}()
	time.Sleep(20 * time.Millisecond)
	r, err := s.BackupDiario(ctx, 7)
	close(parar)
	wg.Wait()
	if err != nil {
		t.Fatalf("backup com escrita concorrente: %v", err)
	}
	if len(errsEscrita) > 0 {
		t.Fatalf("escrita concorrente falhou: %v", errsEscrita[0])
	}
	if inseridas == 0 || !r.Criada {
		t.Fatalf("inseridas=%d criada=%v", inseridas, r.Criada)
	}
	if err := quickCheckArquivo(ctx, r.Caminho); err != nil {
		t.Fatalf("cópia inconsistente: %v", err)
	}
}

// (c) sem espaço: não cria arquivo nenhum e o erro diz quanto falta.
func TestBackupDiarioSemEspacoNaoCopia(t *testing.T) {
	s := abreComDados(t)
	s.backupEnv.espacoLivre = func(string) (uint64, error) { return 100 << 10, nil }
	_, err := s.BackupDiario(context.Background(), 7)
	if err == nil || !strings.Contains(err.Error(), "sem espaço para o backup diário: 0 MB livres, preciso de ") {
		t.Fatalf("erro = %v", err)
	}
	if n := nomesEm(t, filepath.Join(s.dir, "backups")); len(n) != 0 {
		t.Fatalf("criou arquivos sem espaço: %v", n)
	}
}

// (c') espaço exatamente 2× o banco basta; 1 byte a menos não.
func TestBackupDiarioLimiteDeEspaco(t *testing.T) {
	s := abreComDados(t)
	tam := func() uint64 {
		var n uint64
		for _, f := range []string{"mesa.db", "mesa.db-wal"} {
			if fi, err := os.Stat(filepath.Join(s.dir, f)); err == nil {
				n += uint64(fi.Size())
			}
		}
		return n
	}()
	s.backupEnv.espacoLivre = func(string) (uint64, error) { return tam*2 - 1, nil }
	if _, err := s.BackupDiario(context.Background(), 7); err == nil {
		t.Fatal("aceitou espaço < 2× o banco")
	}
	s.backupEnv.espacoLivre = func(string) (uint64, error) { return tam * 2, nil }
	if r, err := s.BackupDiario(context.Background(), 7); err != nil || !r.Criada {
		t.Fatalf("recusou espaço = 2× o banco: %v %+v", err, r)
	}
}

// (d) cópia corrompida: é apagada e vira erro; a poda não roda (as cópias boas ficam).
func TestBackupDiarioCopiaCorrompidaEApagada(t *testing.T) {
	s := abreComDados(t)
	s.backupEnv.agora = relogioEm(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if _, err := s.BackupDiario(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	s.backupEnv.agora = relogioEm(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	s.backupEnv.quickCheck = func(context.Context, string) error { return errors.New("página 3 corrompida") }
	_, err := s.BackupDiario(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "página 3 corrompida") {
		t.Fatalf("erro = %v", err)
	}
	got := nomesEm(t, filepath.Join(s.dir, "backups"))
	if strings.Join(got, ",") != "mesa-diario-20261201.db" {
		t.Fatalf("depois da cópia ruim sobrou %v; quero só a cópia boa de 01/12", got)
	}
}

// A checagem real pega um arquivo que não é um banco.
func TestQuickCheckArquivoRecusaLixo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(p, []byte(strings.Repeat("lixo não é sqlite ", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := quickCheckArquivo(context.Background(), p); err == nil {
		t.Fatal("quick_check aceitou lixo")
	}
}

// (e) dois tiques no mesmo dia (de São Paulo) geram uma cópia só; 23:30 e 00:30 de SP são dias diferentes.
func TestBackupDiarioDoisTiquesNoMesmoDia(t *testing.T) {
	s := abreComDados(t)
	// 01/12 23:30 em SP = 02/12 02:30 UTC.
	s.backupEnv.agora = relogioEm(time.Date(2026, 12, 2, 2, 30, 0, 0, time.UTC))
	r1, err := s.BackupDiario(context.Background(), 7)
	if err != nil || !r1.Criada {
		t.Fatalf("1º: %v %+v", err, r1)
	}
	s.backupEnv.agora = relogioEm(time.Date(2026, 12, 2, 2, 45, 0, 0, time.UTC))
	r2, err := s.BackupDiario(context.Background(), 7)
	if err != nil || r2.Criada || r2.Caminho != r1.Caminho || r2.Copias != 1 {
		t.Fatalf("2º: %v %+v", err, r2)
	}
	if filepath.Base(r1.Caminho) != "mesa-diario-20261201.db" { // data de SP, não UTC
		t.Fatalf("nome = %s", filepath.Base(r1.Caminho))
	}
	s.backupEnv.agora = relogioEm(time.Date(2026, 12, 2, 3, 30, 0, 0, time.UTC)) // 00:30 de 02/12 em SP
	r3, err := s.BackupDiario(context.Background(), 7)
	if err != nil || !r3.Criada || r3.Copias != 2 {
		t.Fatalf("3º: %v %+v", err, r3)
	}
}

func TestBackupDiarioBancoEmMemoriaNaoTem(t *testing.T) {
	s, _ := Open(":memory:")
	defer s.Close()
	if _, err := s.BackupDiario(context.Background(), 7); err == nil {
		t.Fatal("banco em memória não deveria ter backup")
	}
}
