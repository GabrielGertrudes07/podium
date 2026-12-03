package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
	"github.com/GabrielGertrudes07/podium/daemon/internal/remoto"
	"github.com/GabrielGertrudes07/podium/daemon/internal/store"
)

func dec(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decodeB64(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// O vetor do apêndice A da RFC 8291: se a cifra não reproduz estes bytes, nenhum navegador decifra o aviso.
func TestCifraVetorDaRFC8291(t *testing.T) {
	asPriv, err := ecdh.P256().NewPrivateKey(dec(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	uaPub := dec(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"), uaPub, dec(t, "BTBZMqHH6r4Tts7J_aSIgg"), asPriv, dec(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("corpo cifrado diferente do vetor da RFC 8291\n got: %s\nwant: %s", b64.EncodeToString(got), want)
	}
}

// decifra como o navegador faz (RFC 8188 + 8291), com a chave privada do aparelho: derivação escrita de novo, à mão.
func decifrar(t *testing.T, body []byte, uaPriv *ecdh.PrivateKey, authSecret []byte) []byte {
	t.Helper()
	p, err := tentaDecifrar(body, uaPriv, authSecret)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func tentaDecifrar(body []byte, uaPriv *ecdh.PrivateKey, authSecret []byte) ([]byte, error) {
	salt := body[:16]
	rs := binary.BigEndian.Uint32(body[16:20])
	idlen := int(body[20])
	asPub := body[21 : 21+idlen]
	ct := body[21+idlen:]
	if rs != 4096 {
		return nil, fmt.Errorf("record size %d", rs)
	}
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		return nil, err
	}
	secret, err := uaPriv.ECDH(as)
	if err != nil {
		return nil, err
	}
	prkKey, _ := hkdf.Extract(sha256.New, secret, authSecret)
	info := append(append([]byte("WebPush: info\x00"), uaPriv.PublicKey().Bytes()...), asPub...)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	blk, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(blk)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("não decifrou: %w", err)
	}
	if plain[len(plain)-1] != 0x02 {
		return nil, fmt.Errorf("delimitador do último registro = %x", plain[len(plain)-1])
	}
	return plain[:len(plain)-1], nil
}

type aparelho struct {
	priv *ecdh.PrivateKey
	auth []byte
}

func novoAparelho(t *testing.T) aparelho {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	rand.Read(a)
	return aparelho{priv: k, auth: a}
}

func (a aparelho) p256dh() string  { return b64.EncodeToString(a.priv.PublicKey().Bytes()) }
func (a aparelho) authB64() string { return b64.EncodeToString(a.auth) }

func TestCifraIdaEVolta(t *testing.T) {
	a := novoAparelho(t)
	for _, msg := range []string{"x", `{"titulo":"Podium","corpo":"Precisa de você","url":"/#fila"}`, strings.Repeat("ã", 1000)} {
		ct, err := encrypt([]byte(msg), a.priv.PublicKey().Bytes(), a.auth, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := decifrar(t, ct, a.priv, a.auth); string(got) != msg {
			t.Errorf("ida e volta: %q", got)
		}
	}
	// outro aparelho não decifra
	ct, _ := encrypt([]byte("segredo"), a.priv.PublicKey().Bytes(), a.auth, nil, nil)
	outro := novoAparelho(t)
	if _, err := tentaDecifrar(ct, outro.priv, outro.auth); err == nil {
		t.Error("outro aparelho decifrou")
	}
	// entradas ruins
	if _, err := encrypt([]byte("x"), []byte("curta"), a.auth, nil, nil); err == nil {
		t.Error("aceitou chave pública inválida")
	}
	if _, err := encrypt([]byte("x"), a.priv.PublicKey().Bytes(), []byte("curto"), nil, nil); err == nil {
		t.Error("aceitou auth de tamanho errado")
	}
	if _, err := encrypt(make([]byte, 5000), a.priv.PublicKey().Bytes(), a.auth, nil, nil); err == nil {
		t.Error("aceitou corpo maior que um registro")
	}
}

func TestVapidChaveEAssinatura(t *testing.T) {
	dir := t.TempDir()
	k, err := LoadOrCreateKeys(dir)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "vapid.key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("vapid.key: %v %v, quer modo 600", err, fi)
	}
	k2, err := LoadOrCreateKeys(dir)
	if err != nil || k2.PublicKey() != k.PublicKey() {
		t.Fatalf("recarregar deu outra chave: %v", err)
	}
	if len(dec(t, k.PublicKey())) != 65 {
		t.Error("chave pública não tem 65 bytes")
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	h, err := k.authorization("https://fcm.googleapis.com", "mailto:a@b.c", now)
	if err != nil || !strings.HasPrefix(h, "vapid t=") || !strings.HasSuffix(h, ", k="+k.PublicKey()) {
		t.Fatalf("cabeçalho: %q %v", h, err)
	}
	jwt := strings.TrimSuffix(strings.TrimPrefix(h, "vapid t="), ", k="+k.PublicKey())
	p := strings.Split(jwt, ".")
	if len(p) != 3 {
		t.Fatalf("jwt com %d partes", len(p))
	}
	var cl struct {
		Aud string
		Exp int64
		Sub string
	}
	json.Unmarshal(dec(t, p[1]), &cl)
	if cl.Aud != "https://fcm.googleapis.com" || cl.Sub != "mailto:a@b.c" || cl.Exp != now.Add(12*time.Hour).Unix() {
		t.Errorf("claims: %+v (exp máximo da RFC é 24 h)", cl)
	}
	pub := dec(t, k.PublicKey())
	pk := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(pub[1:33]), Y: new(big.Int).SetBytes(pub[33:])}
	sig := dec(t, p[2])
	sum := sha256.Sum256([]byte(p[0] + "." + p[1]))
	if len(sig) != 64 || !ecdsa.Verify(pk, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("assinatura ES256 do VAPID não confere")
	}
	// arquivo corrompido: erro claro, nada de gerar outro par por cima
	os.WriteFile(filepath.Join(dir, "vapid.key"), []byte("lixo"), 0o600)
	if _, err := LoadOrCreateKeys(dir); err == nil {
		t.Error("aceitou vapid.key corrompido")
	}
}

// --- serviço com servidor de push de mentira ---

type fakePush struct {
	mu     sync.Mutex
	status []int // sequência de respostas; a última repete
	hits   int
	bodies [][]byte
	hdrs   []http.Header
	delay  time.Duration
	retry  string
	// bloqueio: se não for nil, o servidor só responde depois que o teste o fechar (espera por evento, não por relógio).
	bloqueio chan struct{}
}

func (f *fakePush) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	i := f.hits
	f.hits++
	f.bodies = append(f.bodies, b)
	f.hdrs = append(f.hdrs, r.Header.Clone())
	st := 201
	if len(f.status) > 0 {
		st = f.status[len(f.status)-1]
		if i < len(f.status) {
			st = f.status[i]
		}
	}
	d, retry, bloqueio := f.delay, f.retry, f.bloqueio
	f.mu.Unlock()
	if bloqueio != nil {
		select {
		case <-bloqueio:
		case <-r.Context().Done():
		}
	}
	if d > 0 {
		time.Sleep(d)
	}
	if retry != "" {
		w.Header().Set("Retry-After", retry)
	}
	w.WriteHeader(st)
}

func (f *fakePush) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.hits }

type ambiente struct {
	svc *Service
	db  *sql.DB
	srv *httptest.Server
	fp  *fakePush
	ap  aparelho
	dev string
	ep  string

	esperas []time.Duration
	mu      sync.Mutex
}

func novoAmbiente(t *testing.T, status ...int) *ambiente {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	keys, err := LoadOrCreateKeys(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakePush{status: status}
	srv := httptest.NewTLSServer(fp)
	t.Cleanup(srv.Close)
	e := &ambiente{db: st.DB(), srv: srv, fp: fp, ap: novoAparelho(t), dev: "dev1", ep: srv.URL + "/wpush/abc"}
	e.svc = New(st.DB(), keys, Options{
		Client:        srv.Client(),
		AllowLoopback: true,
		Backoff:       []time.Duration{time.Second, 4 * time.Second, 16 * time.Second},
		Sleep:         func(d time.Duration) { e.mu.Lock(); e.esperas = append(e.esperas, d); e.mu.Unlock() },
	})
	t.Cleanup(func() { defer func() { recover() }(); e.svc.Close() })
	if _, err := st.DB().Exec(`INSERT INTO device(id,name,created_at,paired_at,token_hash) VALUES ('dev1','Pixel','2026-11-29T12:00:00Z','2026-11-29T12:00:00Z','h')`); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Subscribe(context.Background(), "dev1", e.ep, e.ap.p256dh(), e.ap.authB64()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *ambiente) subs(t *testing.T) int {
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM push_subscription`).Scan(&n)
	return n
}

// fecha a fila e espera o worker esvaziar: depois disso todas as tentativas já aconteceram.
func (e *ambiente) drena() { e.svc.Close() }

func TestNotifyEnviaMensagemFixaCifradaComVapid(t *testing.T) {
	e := novoAmbiente(t)
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.drena()
	if e.fp.count() != 1 {
		t.Fatalf("o servidor de push recebeu %d envios, quer 1", e.fp.count())
	}
	plain := decifrar(t, e.fp.bodies[0], e.ap.priv, e.ap.auth)
	want, _ := json.Marshal(Mensagens[PrecisaDeVoce])
	if string(plain) != string(want) {
		t.Errorf("corpo = %s, quer só a mensagem fixa %s", plain, want)
	}
	h := e.fp.hdrs[0]
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") == "" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") {
		t.Errorf("cabeçalhos: %v", h)
	}
}

// Nada além do texto fixo pode aparecer no corpo, qualquer que seja o tipo.
func TestCorpoDoPushSoTemTextoFixo(t *testing.T) {
	for k, m := range Mensagens {
		b, ok := k.payload()
		if !ok {
			t.Fatalf("kind %d sem payload", k)
		}
		var got Mensagem
		if err := json.Unmarshal(b, &got); err != nil || !reflect.DeepEqual(got, m) {
			t.Errorf("kind %d: %s", k, b)
		}
		if len(b) > 200 {
			t.Errorf("kind %d: corpo de %d bytes", k, len(b))
		}
		if !strings.HasPrefix(m.URL, "/") || strings.Contains(m.URL, "//") {
			t.Errorf("url do clique precisa ser relativa: %q", m.URL)
		}
	}
	if _, ok := Kind(99).payload(); ok {
		t.Error("Kind desconhecido tem payload")
	}
}

func TestNaoDuplicaOMesmoEvento(t *testing.T) {
	e := novoAmbiente(t)
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.svc.Notify(PrecisaDeVoce, "q:2")
	e.svc.Notify(SessaoTerminou, "q:1") // outro tipo com a mesma chave é outro evento
	e.drena()
	if e.fp.count() != 3 {
		t.Fatalf("envios = %d, quer 3 (q:1, q:2 e o de outro tipo)", e.fp.count())
	}
}

func TestEnvio404E410ApagamAAssinatura(t *testing.T) {
	for _, code := range []int{404, 410} {
		e := novoAmbiente(t, code)
		e.svc.Notify(PrecisaDeVoce, "q:1")
		e.drena()
		if e.subs(t) != 0 {
			t.Errorf("HTTP %d não apagou a assinatura", code)
		}
		if e.fp.count() != 1 {
			t.Errorf("HTTP %d: %d tentativas, quer 1 (sem retry)", code, e.fp.count())
		}
	}
}

func TestEnvio429Com5xxFazBackoffELimite(t *testing.T) {
	e := novoAmbiente(t, 429, 503, 201)
	e.fp.retry = "2"
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.drena()
	if e.fp.count() != 3 {
		t.Fatalf("tentativas = %d, quer 3 (429, 503, 201)", e.fp.count())
	}
	if e.subs(t) != 1 {
		t.Error("falha temporária apagou a assinatura")
	}
	if len(e.esperas) != 2 || e.esperas[0] != 2*time.Second || e.esperas[1] != 4*time.Second {
		t.Errorf("esperas = %v, quer [2s 4s] (Retry-After maior que o recuo vence)", e.esperas)
	}
	// sempre 500: para depois de 1 + 3 tentativas e mantém a assinatura
	e2 := novoAmbiente(t, 500)
	e2.svc.Notify(PrecisaDeVoce, "q:1")
	e2.drena()
	if e2.fp.count() != 4 || e2.subs(t) != 1 {
		t.Errorf("5xx: %d tentativas, %d assinaturas; quer 4 e 1", e2.fp.count(), e2.subs(t))
	}
}

func TestOutro4xxDesisteSemApagar(t *testing.T) {
	e := novoAmbiente(t, 400)
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.drena()
	if e.fp.count() != 1 || e.subs(t) != 1 {
		t.Errorf("400: %d tentativas, %d assinaturas; quer 1 e 1", e.fp.count(), e.subs(t))
	}
}

func TestPushForaDoArNaoTravaONotify(t *testing.T) {
	e := novoAmbiente(t)
	bloqueio := make(chan struct{})
	e.fp.mu.Lock()
	e.fp.bloqueio = bloqueio // servidor que não responde até o teste soltar
	e.fp.mu.Unlock()
	feito := make(chan struct{})
	go func() {
		defer close(feito)
		for i := 0; i < 20; i++ {
			e.svc.Notify(PrecisaDeVoce, "q:"+string(rune('a'+i)))
		}
	}()
	select {
	case <-feito: // voltou com o servidor ainda travado: Notify não espera o serviço de push
	case <-time.After(10 * time.Second):
		t.Error("Notify bloqueou esperando o serviço de push")
	}
	close(bloqueio)
	e.drena()
}

// erroDeTimeout é o que o net/http devolve quando o prazo do cliente estoura.
type erroDeTimeout struct{}

func (erroDeTimeout) Error() string   { return "i/o timeout" }
func (erroDeTimeout) Timeout() bool   { return true }
func (erroDeTimeout) Temporary() bool { return true }

// transporteQueEstoura simula o prazo estourado sem esperar relógio nenhum: sob carga, um prazo de 50 ms contra um
// servidor de 150 ms deixava a requisição nem chegar ao servidor (tentativas contadas a menos).
type transporteQueEstoura struct{ n atomic.Int32 }

func (t *transporteQueEstoura) RoundTrip(*http.Request) (*http.Response, error) {
	t.n.Add(1)
	return nil, erroDeTimeout{}
}

func TestTimeoutDoServicoDePushRecua(t *testing.T) {
	e := novoAmbiente(t)
	tr := &transporteQueEstoura{}
	e.svc.opt.Client = &http.Client{Transport: tr}
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.drena()
	if n := tr.n.Load(); n != 4 {
		t.Errorf("tentativas = %d, quer 4 (1 + 3 recuos)", n)
	}
	if e.subs(t) != 1 {
		t.Error("timeout apagou a assinatura")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.esperas) != 3 {
		t.Errorf("esperas = %v, quer os 3 recuos", e.esperas)
	}
}

func TestDispositivoRevogadoNaoRecebe(t *testing.T) {
	e := novoAmbiente(t)
	e.db.Exec(`UPDATE device SET revoked_at='2026-11-29T13:00:00Z' WHERE id='dev1'`)
	e.svc.Notify(PrecisaDeVoce, "q:1")
	e.drena()
	if e.fp.count() != 0 {
		t.Errorf("dispositivo revogado recebeu %d aviso(s)", e.fp.count())
	}
}

func TestAssinaturaValidaERecusaSSRF(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	defer st.Close()
	st.Migrate(context.Background())
	keys, _ := LoadOrCreateKeys(t.TempDir())
	s := New(st.DB(), keys, Options{}) // padrão de produção: sem loopback
	defer s.Close()
	st.DB().Exec(`INSERT INTO device(id,name,created_at) VALUES ('d','x','2026-11-29T12:00:00Z')`)
	a := novoAparelho(t)
	ctx := context.Background()
	ruins := []string{
		"http://push.example.com/x", "ftp://push.example.com/x", "https://127.0.0.1/x", "https://localhost/x", "https://foo.localhost/x",
		"https://10.0.0.5/x", "https://192.168.1.10/x", "https://172.16.0.1/x", "https://169.254.169.254/latest/meta-data", "https://[::1]/x",
		"https://0.0.0.0/x", "https://100.100.100.100/x", "https://100.64.3.7/x", "https://[64:ff9b::7f00:1]/x", "https://198.18.0.1/x", "https://push.example.com:6379/x", "https://user:senha@push.example.com/x", "https://nas.local/x", "https://svc.internal/x", "", "https:///x",
		"https://push.example.com/" + strings.Repeat("a", 3000),
	}
	for _, ep := range ruins {
		err := s.Subscribe(ctx, "d", ep, a.p256dh(), a.authB64())
		var bad *remoto.BadSubscription
		if err == nil || !asBad(err, &bad) {
			t.Errorf("endpoint %.50q: %v, quer BadSubscription", ep, err)
		}
	}
	if err := s.Subscribe(ctx, "d", "https://fcm.googleapis.com/fcm/send/abc", a.p256dh(), a.authB64()); err != nil {
		t.Errorf("endpoint público https recusado: %v", err)
	}
	// repetir é idempotente
	if err := s.Subscribe(ctx, "d", "https://fcm.googleapis.com/fcm/send/abc", a.p256dh(), a.authB64()); err != nil {
		t.Errorf("reassinar: %v", err)
	}
	var n int
	st.DB().QueryRow(`SELECT COUNT(*) FROM push_subscription`).Scan(&n)
	if n != 1 {
		t.Errorf("%d assinaturas, quer 1", n)
	}
	// chaves inválidas
	for _, c := range [][2]string{{"", a.authB64()}, {"AAAA", a.authB64()}, {a.p256dh(), ""}, {a.p256dh(), "AAAA"}, {b64.EncodeToString(make([]byte, 65)), a.authB64()}} {
		if err := s.Subscribe(ctx, "d", "https://push.example.com/y", c[0], c[1]); err == nil {
			t.Errorf("chaves ruins aceitas: %.10q %.10q", c[0], c[1])
		}
	}
	// o cliente padrão também não disca destino privado (cobre DNS que aponta para dentro)
	hits := int32(0)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { atomic.AddInt32(&hits, 1) }))
	defer srv.Close()
	st.DB().Exec(`INSERT INTO push_subscription(id,device_id,endpoint,p256dh,auth,created_at) VALUES ('forçada','d',?,?,?,'2026-11-29T12:00:00Z')`, srv.URL, a.p256dh(), a.authB64())
	_, _, err := s.uma(ctx, sub{id: "forçada", endpoint: srv.URL, p256dh: a.p256dh(), auth: a.authB64()}, []byte("x"))
	if err == nil || atomic.LoadInt32(&hits) != 0 {
		t.Errorf("o cliente padrão conectou em loopback: err=%v hits=%d", err, hits)
	}
}

func asBad(err error, target **remoto.BadSubscription) bool {
	b, ok := err.(*remoto.BadSubscription)
	if ok {
		*target = b
	}
	return ok
}

func TestUnsubscribeSoApagaAsDoProprioDispositivo(t *testing.T) {
	e := novoAmbiente(t)
	ctx := context.Background()
	e.svc.Unsubscribe(ctx, "outro", e.ep)
	if e.subs(t) != 1 {
		t.Fatal("outro dispositivo apagou a assinatura")
	}
	e.svc.Unsubscribe(ctx, "dev1", e.ep)
	e.svc.Unsubscribe(ctx, "dev1", e.ep) // idempotente
	if e.subs(t) != 0 {
		t.Fatal("não apagou")
	}
}

// --- eventos do daemon viram avisos ---

func TestEscutarTraduzEventos(t *testing.T) {
	e := novoAmbiente(t)
	ev := make(chan api.Event, 16)
	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan struct{})
	filha := map[string]bool{"filha": true}
	go func() { e.svc.Escutar(ctx, ev, func(id string) bool { return filha[id] }); close(feito) }()

	envia := func(typ string, d any, at string) { ev <- api.Event{Type: typ, At: at, Data: d} }
	// pedido novo na fila → 1 aviso; o status "precisa de você" da MESMA sessão logo depois não gera outro
	envia(api.EventQueueAdded, api.QueueItem{ID: "q1", SessionID: "s1", Status: api.QueuePendente}, "2026-11-29T12:00:00Z")
	envia(api.EventSessionStatus, api.SessionStatusData{SessionID: "s1", Status: api.StatusPrecisaVoce, Previous: api.StatusAtiva}, "2026-11-29T12:00:01Z")
	// pedido já decidido não avisa
	envia(api.EventQueueAdded, api.QueueItem{ID: "q2", SessionID: "s2", Status: api.QueueAprovado}, "2026-11-29T12:00:02Z")
	// status igual ao anterior: nada
	envia(api.EventSessionStatus, api.SessionStatusData{SessionID: "s3", Status: api.StatusAtiva, Previous: api.StatusAtiva}, "2026-11-29T12:00:03Z")
	// sessão que terminou → 1 aviso; executora (filha de orquestradora) → nenhum
	envia(api.EventSessionStatus, api.SessionStatusData{SessionID: "s4", Status: api.StatusEncerrada, Previous: api.StatusAtiva}, "2026-11-29T12:00:04Z")
	envia(api.EventSessionStatus, api.SessionStatusData{SessionID: "filha", Status: api.StatusEncerrada, Previous: api.StatusAtiva}, "2026-11-29T12:00:05Z")
	close(ev)
	<-feito
	cancel()
	e.drena()
	if e.fp.count() != 2 {
		t.Fatalf("avisos = %d, quer 2 (precisa de você + sessão terminou)", e.fp.count())
	}
	var corpos []string
	for _, b := range e.fp.bodies {
		corpos = append(corpos, string(decifrar(t, b, e.ap.priv, e.ap.auth)))
	}
	juntos := strings.Join(corpos, "|")
	if !strings.Contains(juntos, "Precisa de você") || !strings.Contains(juntos, "Sessão terminou") {
		t.Errorf("corpos: %v", corpos)
	}
}

// Plano 59B: só o esforço que passou a esperar o dono avisa, com texto fixo (sem título nem valores do esforço); a atualização
// comum do esforço não vira push.
func TestEscutarAvisaPlanoParaAprovar(t *testing.T) {
	e := novoAmbiente(t)
	ev := make(chan api.Event, 8)
	ctx, cancel := context.WithCancel(context.Background())
	feito := make(chan struct{})
	go func() { e.svc.Escutar(ctx, ev, nil); close(feito) }()
	ef := api.Effort{ID: "e1", Title: "SEGREDO-do-esforço", State: api.EffortAguardandoAprovacao, Version: 2, Pending: "plano", BudgetUSD: 12.34}
	ev <- api.Event{Type: api.EventEffortUpdated, At: "2026-11-29T12:00:00Z", Data: ef} // só atualização: nada
	ev <- api.Event{Type: api.EventEffortApproval, At: "2026-11-29T12:00:01Z", Data: ef}
	ef.State = api.EffortExecutando
	ev <- api.Event{Type: api.EventEffortApproval, At: "2026-11-29T12:00:02Z", Data: ef} // não está aguardando: nada
	close(ev)
	<-feito
	cancel()
	e.drena()
	if e.fp.count() != 1 {
		t.Fatalf("avisos = %d, quer 1 (plano para aprovar)", e.fp.count())
	}
	corpo := string(decifrar(t, e.fp.bodies[0], e.ap.priv, e.ap.auth))
	if !strings.Contains(corpo, "Plano para aprovar") || strings.Contains(corpo, "SEGREDO") || strings.Contains(corpo, "12.34") {
		t.Errorf("corpo = %s", corpo)
	}
}

func TestNotifyDepoisDeCloseNaoPanica(t *testing.T) {
	e := novoAmbiente(t)
	e.drena()
	e.svc.Notify(PrecisaDeVoce, "q:x") // não pode derrubar o daemon no desligamento
}

// --- plano 105: botões Aprovar/Recusar no aviso ---

func TestAvisoDeItemTemAcoesSoParaRiscoBaixoEMedio(t *testing.T) {
	casos := []struct {
		risco string
		kind  string
		acoes bool
	}{
		{api.RiscoBaixo, api.QueueAprovacao, true},
		{api.RiscoMedio, api.QueueAprovacao, true},
		{api.RiscoAlto, api.QueueAprovacao, false},
		{api.RiscoMedio, api.QueuePergunta, false}, // pergunta/plano exigem resposta: só abrem o app
	}
	for i, c := range casos {
		e := novoAmbiente(t)
		ev := make(chan api.Event, 2)
		ev <- api.Event{Type: api.EventQueueAdded, At: "2026-11-29T12:00:00Z",
			Data: api.QueueItem{ID: "q1", SessionID: "s1", Kind: c.kind, Risk: c.risco, Status: api.QueuePendente, Command: "SEGREDO-cmd"}}
		close(ev)
		e.svc.Escutar(context.Background(), ev, nil)
		e.drena()
		if e.fp.count() != 1 {
			t.Fatalf("caso %d: avisos = %d", i, e.fp.count())
		}
		var m Mensagem
		plain := decifrar(t, e.fp.bodies[0], e.ap.priv, e.ap.auth)
		if err := json.Unmarshal(plain, &m); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(plain), "SEGREDO") {
			t.Errorf("caso %d: comando vazou no push: %s", i, plain)
		}
		if c.acoes {
			if len(m.Actions) != 2 || m.Actions[0].Action != "aprovar" || m.Actions[1].Action != "recusar" || m.QueueID != "q1" || m.Risco != c.risco || m.Token == "" {
				t.Errorf("caso %d: faltam ações/token: %s", i, plain)
			}
			if !e.svc.ConsumirAcao("q1", m.Token) {
				t.Errorf("caso %d: o token do aviso não vale para o item", i)
			}
		} else if len(m.Actions) != 0 || m.Token != "" || m.QueueID != "" {
			t.Errorf("caso %d: aviso sem botões não pode levar token: %s", i, plain)
		}
	}
}

func TestTokenDeAcaoUsoUnicoItemEExpiracao(t *testing.T) {
	e := novoAmbiente(t)
	agora := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	e.svc.opt.Now = func() time.Time { return agora }
	t1 := e.svc.NovaAcao("q1")
	if e.svc.ConsumirAcao("q2", t1) {
		t.Error("token valeu para outro item")
	}
	if e.svc.ConsumirAcao("q1", t1) {
		t.Error("token de item errado deveria ter sido gasto na tentativa")
	}
	t2 := e.svc.NovaAcao("q1")
	if !e.svc.ConsumirAcao("q1", t2) {
		t.Error("token válido recusado")
	}
	if e.svc.ConsumirAcao("q1", t2) {
		t.Error("token reutilizado")
	}
	t3 := e.svc.NovaAcao("q1")
	agora = agora.Add(ValidadeAcao + time.Second)
	if e.svc.ConsumirAcao("q1", t3) {
		t.Error("token expirado valeu")
	}
	if e.svc.ConsumirAcao("q1", "") || e.svc.ConsumirAcao("q1", "inventado") {
		t.Error("token vazio/inventado valeu")
	}
}

// Plano 66: os Kinds de funcionário têm texto fixo e genérico: sem nome, entrega ou erro, e todos abrem a tela dos funcionários.
func TestMensagensDeFuncionarioSaoFixasEGenericas(t *testing.T) {
	quer := map[Kind]string{
		FuncionarioEntregou: "Um agente entregou um relatório",
		FuncionarioAlerta:   "Um agente precisa de você",
		FuncionarioFalhou:   "Um agente falhou",
		FuncionarioPausado:  "Um agente foi pausado",
		FuncionarioNaoRodou: "Um agente não rodou",
		FuncionarioAprovar:  "Um agente espera sua aprovação", // plano 142
	}
	for k, corpo := range quer {
		m, ok := Mensagens[k]
		if !ok || m.Corpo != corpo || m.URL != "/#funcionarios" || m.Titulo != "Podium" {
			t.Errorf("kind %d: %+v, quer corpo %q e url /#funcionarios", k, m, corpo)
		}
		if m.QueueID != "" || m.Token != "" || len(m.Actions) != 0 || m.Risco != "" {
			t.Errorf("kind %d carrega campo livre: %+v", k, m)
		}
	}
}
