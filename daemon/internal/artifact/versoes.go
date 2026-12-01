package artifact

import "sync"

// Versoes guarda em memória o conteúdo de cada gravação de um artifact (o evento `artifact` sobe a versão a cada Write/Edit),
// para o painel mostrar as versões anteriores mesmo depois de o arquivo mudar. Limites: poucas versões por artifact e um teto
// global (as mais antigas saem primeiro). Reiniciar o daemon zera: a versão atual sempre vem do arquivo.
type Versoes struct {
	mu     sync.Mutex
	itens  []versao // ordem de entrada (a primeira é a mais antiga)
	total  int
	porArt int
	teto   int
}

type versao struct {
	sessao, art string
	n           int
	path        string
	dados       []byte
}

// NovasVersoes: porArt versões por artifact e teto bytes no total (0 = padrões: 8 e 64 MB).
func NovasVersoes(porArt, teto int) *Versoes {
	if porArt <= 0 {
		porArt = 8
	}
	if teto <= 0 {
		teto = 64 << 20
	}
	return &Versoes{porArt: porArt, teto: teto}
}

// Guardar registra a versão n de art (cópia dos bytes). Dados acima de MaxBytes não são guardados.
func (v *Versoes) Guardar(sessao, art string, n int, path string, dados []byte) {
	if v == nil || len(dados) > MaxBytes {
		return
	}
	cp := append([]byte(nil), dados...)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.itens = append(v.itens, versao{sessao: sessao, art: art, n: n, path: path, dados: cp})
	v.total += len(cp)
	// por artifact: tira as mais antigas além do limite
	cont := 0
	for i := len(v.itens) - 1; i >= 0; i-- {
		if v.itens[i].sessao == sessao && v.itens[i].art == art {
			cont++
			if cont > v.porArt {
				v.total -= len(v.itens[i].dados)
				v.itens = append(v.itens[:i], v.itens[i+1:]...)
			}
		}
	}
	for v.total > v.teto && len(v.itens) > 1 {
		v.total -= len(v.itens[0].dados)
		v.itens = v.itens[1:]
	}
}

// Obter devolve o caminho e os bytes da versão n de art, se ainda estão guardados.
func (v *Versoes) Obter(sessao, art string, n int) (string, []byte, bool) {
	if v == nil {
		return "", nil, false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, it := range v.itens {
		if it.sessao == sessao && it.art == art && it.n == n {
			return it.path, it.dados, true
		}
	}
	return "", nil, false
}

// Esquecer apaga tudo de uma sessão (ao encerrar).
func (v *Versoes) Esquecer(sessao string) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	out := v.itens[:0]
	v.total = 0
	for _, it := range v.itens {
		if it.sessao != sessao {
			out = append(out, it)
			v.total += len(it.dados)
		}
	}
	v.itens = out
}
