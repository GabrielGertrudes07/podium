package artifact

import (
	"encoding/base64"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Embutir troca as referências RELATIVAS de um HTML por conteúdo embutido (plano 67d, decisão Q4 do dono): <img src> vira data URI,
// <link rel=stylesheet href> vira <style>, <script src> vira <script> em linha, e url(...) em CSS (em <style>, style="" e nos CSS
// embutidos) vira data URI. Só entra arquivo que esteja dentro de raiz (a pasta da sessão, links resolvidos), seja comum e caiba
// nos limites. O que não der para embutir fica como está (o CSP do iframe bloqueia) e é contado em omitidos.
//
// Também remove todo <meta http-equiv=...> (refresh navega sem clique; o valor pode vir com entidades HTML, então não se olha o valor).
func Embutir(html []byte, dirHTML, raiz string) (saida []byte, omitidos int) {
	e := &embutidor{raiz: raiz}
	s := string(html)
	s = reRefresh.ReplaceAllString(s, "")
	s = reLinkTag.ReplaceAllStringFunc(s, func(tag string) string { return e.link(tag, dirHTML) })
	s = reScriptSrcTag.ReplaceAllStringFunc(s, func(tag string) string { return e.script(tag, dirHTML) })
	s = reImgTag.ReplaceAllStringFunc(s, func(tag string) string { return e.atributo(tag, dirHTML) })
	s = reStyleBloco.ReplaceAllStringFunc(s, func(bloco string) string { return e.styleBloco(bloco, dirHTML) })
	s = reStyleAttr.ReplaceAllStringFunc(s, func(attr string) string { return e.styleAttr(attr, dirHTML) })
	return []byte(s), e.omitidos
}

var (
	reRefresh      = regexp.MustCompile(`(?is)<meta\b[^>]*\bhttp-equiv\b[^>]*>`)
	reLinkTag      = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reScriptSrcTag = regexp.MustCompile(`(?is)<script\b[^>]*\bsrc\s*=[^>]*>\s*</script\s*>`)
	reImgTag       = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reStyleBloco   = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style\s*>`)
	reStyleAttr    = regexp.MustCompile(`(?is)\bstyle\s*=\s*"[^"]*"|\bstyle\s*=\s*'[^']*'`)
	reAttrSrc      = regexp.MustCompile(`(?is)(\bsrc\s*=\s*)(?:"([^"]*)"|'([^']*)')`)
	reAttrHref     = regexp.MustCompile(`(?is)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reAttrRel      = regexp.MustCompile(`(?is)\brel\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reCSSURL       = regexp.MustCompile(`(?is)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)"'\s]*))\s*\)`)
	reEsquema      = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

type embutidor struct {
	raiz     string
	total    int
	quantos  int
	omitidos int
}

var mimeAsset = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".svg": "image/svg+xml", ".ico": "image/x-icon", ".avif": "image/avif",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".css": "text/css", ".js": "text/javascript", ".mjs": "text/javascript",
}

// ehRelativa: referência que aponta para um arquivo da pasta (sem esquema, sem //, sem /, sem #).
func ehRelativa(ref string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && !strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "#") && !reEsquema.MatchString(ref)
}

// carregar lê o arquivo relativo (dentro de raiz, limites respeitados). ok=false: não embutiu (e conta como omitido).
func (e *embutidor) carregar(ref, base string, exts ...string) (mime string, dados []byte, real string, ok bool) {
	if !ehRelativa(ref) {
		return "", nil, "", false // não é da pasta (http, data:, /abs): não conta como omitido
	}
	// Muitas referências que falham (HTML de 5 MB com milhares de <img src="nao-existe.png">) não custam um EvalSymlinks cada.
	if e.omitidos >= MaxFalhas {
		return "", nil, "", false
	}
	falha := func() (string, []byte, string, bool) { e.omitidos++; return "", nil, "", false }
	limpa := ref
	if i := strings.IndexAny(limpa, "?#"); i >= 0 {
		limpa = limpa[:i]
	}
	if d, err := url.PathUnescape(limpa); err == nil {
		limpa = d
	}
	ext := strings.ToLower(filepath.Ext(limpa))
	mime = mimeAsset[ext]
	permitido := false
	for _, x := range exts {
		if ext == x {
			permitido = true
		}
	}
	if mime == "" || !permitido || e.quantos >= MaxAssets {
		return falha()
	}
	r, okp := resolver(e.raiz, filepath.Join(base, filepath.FromSlash(limpa)))
	if !okp {
		return falha()
	}
	b, err := lerComLimite(e.raiz, r, MaxAssetBytes)
	if err != nil || e.total+len(b) > MaxAssetsTotal {
		return falha()
	}
	e.total += len(b)
	e.quantos++
	return mime, b, r, true
}

func dataURI(mime string, b []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

var extImagem = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".avif"}

// atributo troca src="..." de uma tag <img>.
func (e *embutidor) atributo(tag, base string) string {
	return reAttrSrc.ReplaceAllStringFunc(tag, func(m string) string {
		sub := reAttrSrc.FindStringSubmatch(m)
		ref := sub[2]
		if ref == "" {
			ref = sub[3]
		}
		mime, b, _, ok := e.carregar(ref, base, extImagem...)
		if !ok {
			return m
		}
		return sub[1] + `"` + dataURI(mime, b) + `"`
	})
}

func valorAttr(re *regexp.Regexp, tag string) string {
	sub := re.FindStringSubmatch(tag)
	if sub == nil {
		return ""
	}
	if sub[1] != "" {
		return sub[1]
	}
	return sub[2]
}

// link troca <link rel="stylesheet" href="x.css"> por <style> com o CSS (e os url() dele embutidos).
func (e *embutidor) link(tag, base string) string {
	if !strings.Contains(strings.ToLower(valorAttr(reAttrRel, tag)), "stylesheet") {
		return tag
	}
	_, b, real, ok := e.carregar(valorAttr(reAttrHref, tag), base, ".css")
	if !ok {
		return tag
	}
	css := e.cssURLs(string(b), filepath.Dir(real))
	return "<style>" + escapaFechamento(css, "</style") + "</style>"
}

// script troca <script src="x.js"></script> por <script> em linha (mantém os outros atributos, como type="module").
func (e *embutidor) script(tag, base string) string {
	abre := tag[:strings.Index(tag, ">")+1]
	ref := ""
	if sub := reAttrSrc.FindStringSubmatch(abre); sub != nil {
		ref = sub[2]
		if ref == "" {
			ref = sub[3]
		}
	}
	_, b, _, ok := e.carregar(ref, base, ".js", ".mjs")
	if !ok {
		return tag
	}
	attrs := reAttrSrc.ReplaceAllString(abre, "")
	return attrs + escapaFechamento(string(b), "</script") + "</script>"
}

func (e *embutidor) styleBloco(bloco, base string) string {
	i := strings.Index(bloco, ">")
	j := strings.LastIndex(strings.ToLower(bloco), "</style")
	if i < 0 || j < i {
		return bloco
	}
	return bloco[:i+1] + e.cssURLs(bloco[i+1:j], base) + bloco[j:]
}

func (e *embutidor) styleAttr(attr, base string) string {
	aspas := `"`
	if strings.Contains(attr, `="`) && strings.Index(attr, `="`) < strings.Index(attr+`='`, `='`) {
		aspas = `'` // o atributo usa aspas duplas: o url() embutido usa simples para não fechá-lo
	}
	return e.cssURLsComAspas(attr, base, aspas)
}

// cssURLs troca url(rel) por data URI (imagens e fontes).
func (e *embutidor) cssURLs(css, base string) string {
	return e.cssURLsComAspas(css, base, `"`)
}

func (e *embutidor) cssURLsComAspas(css, base, aspas string) string {
	return reCSSURL.ReplaceAllStringFunc(css, func(m string) string {
		sub := reCSSURL.FindStringSubmatch(m)
		ref := sub[1] + sub[2] + sub[3]
		mime, b, _, ok := e.carregar(ref, base, append([]string{".woff", ".woff2", ".ttf", ".otf"}, extImagem...)...)
		if !ok {
			return m
		}
		return "url(" + aspas + dataURI(mime, b) + aspas + ")"
	})
}

// escapaFechamento impede que o conteúdo embutido feche a tag que o contém.
func escapaFechamento(s, fecha string) string {
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(fecha))
	return re.ReplaceAllStringFunc(s, func(m string) string { return "<\\" + m[1:] })
}
