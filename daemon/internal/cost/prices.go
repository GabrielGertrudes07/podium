package cost

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
)

//go:embed prices.json
var defaultPricesJSON []byte

// Price é o preço de um modelo em US$ por milhão de tokens.
type Price struct {
	In           float64 `json:"in"`
	Out          float64 `json:"out"`
	CacheWrite5m float64 `json:"cache_write_5m"`
	CacheRead    float64 `json:"cache_read"`
	// Catálogo (plano 59A): o mesmo arquivo diz quais modelos existem para o app. Agente vazio = claude.
	// SemPreco: o modelo aparece na lista mas não tem preço (custo 0 e alerta modelo_sem_preco).
	Agente   string `json:"agente,omitempty"`
	Rotulo   string `json:"rotulo,omitempty"`
	Contexto int64  `json:"contexto,omitempty"` // janela de contexto em tokens; 0 = desconhecida
	Ordem    int    `json:"ordem,omitempty"`
	SemPreco bool   `json:"sem_preco,omitempty"`
	// Esforcos (plano 14): níveis de esforço que o modelo aceita (fonte em "fonte_esforcos" do prices.json). Vazio = api.EffortsPadrao.
	Esforcos []string `json:"esforcos,omitempty"`
}

// Prices é a tabela de preços versionada (prices.json; override opcional em arquivo).
type Prices struct {
	Version  string           `json:"version"`
	Cache1h  float64          `json:"cache_1h_multiplicador_da_entrada"`
	Modelos  map[string]Price `json:"modelos"`
	overFile string
}

// Usage são os tokens de uma mensagem, já separados por tipo de cobrança.
type Usage struct {
	In, Out, CacheRead, CacheWrite5m, CacheWrite1h int64
}

// DefaultPrices carrega a tabela embutida.
func DefaultPrices() (*Prices, error) { return parsePrices(defaultPricesJSON) }

// LoadPrices carrega a tabela embutida e, se overridePath existir, a substitui por ela.
func LoadPrices(overridePath string) (*Prices, error) {
	if overridePath != "" {
		b, err := os.ReadFile(overridePath)
		if err == nil {
			p, perr := parsePrices(b)
			if perr != nil {
				return nil, fmt.Errorf("preços em %s: %w", overridePath, perr)
			}
			return p, nil
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	return DefaultPrices()
}

func parsePrices(b []byte) (*Prices, error) {
	var p Prices
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	if p.Cache1h <= 0 {
		p.Cache1h = 2
	}
	if p.Modelos == nil {
		p.Modelos = map[string]Price{}
	}
	return &p, nil
}

// Has diz se o modelo tem preço na tabela.
func (p *Prices) Has(model string) bool {
	m, ok := p.Modelos[model]
	return ok && !m.SemPreco
}

// Cost calcula o custo em US$; ok=false quando o modelo não tem preço (custo 0).
func (p *Prices) Cost(model string, u Usage) (usd float64, ok bool) {
	pr, found := p.Modelos[model]
	if !found || pr.SemPreco {
		return 0, false
	}
	v := float64(u.In)*pr.In + float64(u.Out)*pr.Out + float64(u.CacheWrite5m)*pr.CacheWrite5m +
		float64(u.CacheWrite1h)*pr.In*p.Cache1h + float64(u.CacheRead)*pr.CacheRead
	return v / 1e6, true
}

// EmbeddedPricesJSON devolve o prices.json embutido no binário, byte a byte (subcomando `podiumd precos`).
func EmbeddedPricesJSON() []byte { return append([]byte(nil), defaultPricesJSON...) }
