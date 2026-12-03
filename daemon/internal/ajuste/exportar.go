package ajuste

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/GabrielGertrudes07/podium/daemon/internal/api"
)

// Formato do arquivo de export/import (desenho das Configurações).
const (
	FormatoArquivo       = "podium-config"
	VersaoFormatoArquivo = 1
	predefinicaoCompleta = "completo"
)

// Exportar monta o arquivo podium-config.json: só chaves do catálogo, nunca segredo (valor que parece senha/token vira "omitidos"),
// token, dispositivo, perfil, histórico ou estado de sessão. Sem caminhos=true, ajustes de caminho e a raiz dos projetos não saem
// (projetos saem pelo nome da pasta).
func (s *Service) Exportar(ctx context.Context, caminhos bool) (api.ConfigArquivo, error) {
	if err := s.Sincronizar(ctx); err != nil {
		return api.ConfigArquivo{}, err
	}
	arq := api.ConfigArquivo{
		Formato: FormatoArquivo, VersaoFormato: VersaoFormatoArquivo, Podium: s.opt.VersaoPodium,
		ExportadoEm: s.agora(), PredefinicaoBase: predefinicaoCompleta,
		Instalacao: map[string]json.RawMessage{}, Projetos: map[string]map[string]json.RawMessage{},
		Skills: map[string]bool{}, PredefinicoesUsuario: []api.ConfigPredefinicaoUsuario{}, Omitidos: []string{},
	}
	if s.opt.Predefinicao != nil {
		if id, _ := s.opt.Predefinicao(ctx); id != "" {
			arq.PredefinicaoBase = id
		}
	}
	escopos, err := s.escoposComLinhas(ctx)
	if err != nil {
		return arq, err
	}
	usados := map[string]bool{}
	for _, esc := range escopos {
		linhas, err := linhasDe(ctx, s.opt.DB, esc)
		if err != nil {
			return arq, err
		}
		proj := esc != escopoInstalacao
		alvo := arq.Instalacao
		nome := ""
		if proj {
			raiz := strings.TrimPrefix(esc, "projeto:")
			nome = raiz
			if !caminhos {
				nome = nomeUnico(filepath.Base(raiz), usados)
			}
			usados[nome] = true
			alvo = map[string]json.RawMessage{}
		}
		for chave, raw := range linhas {
			it, ok := s.porChave[chave]
			if !ok || (it.Caminho && !caminhos) {
				continue
			}
			rot := chave
			if proj {
				if !contem(it.Escopos, api.ConfigEscopoProjeto) {
					continue
				}
				rot = "projetos." + nome + "." + chave
			} else if !contem(it.Escopos, api.ConfigEscopoInstalacao) {
				continue
			}
			if ContemSegredo(raw) {
				arq.Omitidos = append(arq.Omitidos, rot+": parece conter uma senha ou chave")
				continue
			}
			n, ok := s.lido(chave, raw)
			if !ok {
				continue
			}
			alvo[chave] = json.RawMessage(canon(n))
		}
		if proj && len(alvo) > 0 {
			arq.Projetos[nome] = alvo
		}
	}
	sort.Strings(arq.Omitidos)
	return arq, nil
}

func nomeUnico(base string, usados map[string]bool) string {
	n := base
	for i := 2; usados[n]; i++ {
		n = fmt.Sprintf("%s-%d", base, i)
	}
	return n
}

func (s *Service) escoposComLinhas(ctx context.Context) ([]string, error) {
	rows, err := s.opt.DB.QueryContext(ctx, `SELECT DISTINCT escopo FROM ajuste ORDER BY escopo`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Importar lê o corpo de um podium-config.json. aplicar=false só mostra a diferença; aplicar=true grava tudo-ou-nada como um lote
// (origem "import") e exige a versão atual no campo "versao". Valor inválido bloqueia o arquivo inteiro (Invalidos). O que não se aplica
// a esta máquina (chave desconhecida, projeto sem pasta, skills, predefinições) vai em Ignorados.
func (s *Service) Importar(ctx context.Context, corpo []byte, aplicar bool) (api.ConfigImportResultado, error) {
	res := api.ConfigImportResultado{Diferencas: []api.ConfigDiferenca{}, Ignorados: []api.ConfigIgnorado{}, Invalidos: map[string]string{}, Avisos: []string{},
		Impacto: ImpactoDe(nil)}
	// versão do formato ANTES da leitura estrita: um arquivo mais novo pode ter campos que este Podium não conhece.
	var cab struct {
		Formato       string `json:"formato"`
		VersaoFormato int    `json:"versao_formato"`
	}
	if err := json.Unmarshal(corpo, &cab); err != nil {
		return res, &ErroInvalido{Msg: "o arquivo não é um JSON válido"}
	}
	if cab.Formato != FormatoArquivo {
		return res, &ErroInvalido{Msg: "Este arquivo não é uma configuração do Podium."}
	}
	if cab.VersaoFormato > VersaoFormatoArquivo {
		return res, &ErroInvalido{Msg: "Este arquivo é de uma versão mais nova do Podium. Atualize antes de importar."}
	}
	if cab.VersaoFormato < 1 {
		return res, &ErroInvalido{Msg: "O arquivo não informa a versão do formato."}
	}
	var arq api.ConfigArquivo
	dec := json.NewDecoder(bytes.NewReader(corpo))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&arq); err != nil {
		return res, &ErroInvalido{Msg: "arquivo de configuração inválido: " + err.Error()}
	}
	var versao *int64
	if aplicar {
		if arq.Versao == nil {
			return res, &ErroInvalido{Msg: `informe "versao" (a versão atual da configuração) para aplicar`}
		}
		versao = arq.Versao
	}
	ignorar := func(chave, motivo string) {
		res.Ignorados = append(res.Ignorados, api.ConfigIgnorado{Chave: chave, Motivo: motivo})
	}

	var ps []pedido
	adiciona := func(escopo, nome string, vals map[string]json.RawMessage) {
		chaves := make([]string, 0, len(vals))
		for k := range vals {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		for _, k := range chaves {
			rot := k
			if nome != "" {
				rot = "projetos." + nome + "." + k
			}
			it, ok := s.porChave[k]
			switch {
			case !ok:
				ignorar(rot, "ajuste que este Podium não conhece")
			case escopo == escopoInstalacao && !contem(it.Escopos, api.ConfigEscopoInstalacao):
				ignorar(rot, "este ajuste só vale por projeto")
			case escopo != escopoInstalacao && !contem(it.Escopos, api.ConfigEscopoProjeto):
				ignorar(rot, "este ajuste vale para toda a instalação, não por projeto")
			default:
				if _, trava := s.doAmbiente(it); trava {
					ignorar(rot, fmt.Sprintf("definido pela variável %s no serviço do Podium", it.Ambiente))
					continue
				}
				ps = append(ps, pedido{escopo: escopo, chave: k, rotuloErro: rot, raw: vals[k]})
			}
		}
	}
	adiciona(escopoInstalacao, "", arq.Instalacao)
	nomes := make([]string, 0, len(arq.Projetos))
	for n := range arq.Projetos {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	for _, nome := range nomes {
		raiz, ok := arq.Associacoes[nome]
		if !ok && filepath.IsAbs(nome) {
			raiz, ok = nome, true
		}
		if !ok {
			ignorar("projetos."+nome, "projeto sem pasta nesta máquina: associe uma pasta ou descarte")
			continue
		}
		if raiz == "" {
			ignorar("projetos."+nome, "projeto descartado")
			continue
		}
		if st, err := os.Stat(raiz); err != nil || !st.IsDir() {
			ignorar("projetos."+nome, "a pasta "+raiz+" não existe nesta máquina")
			continue
		}
		esc, err := escopoDeProjeto(raiz)
		if err != nil {
			ignorar("projetos."+nome, "a pasta associada não é um caminho absoluto")
			continue
		}
		adiciona(esc, nome, arq.Projetos[nome])
	}
	for id := range arq.Skills {
		ignorar("skills."+id, "skills são importadas numa versão futura")
	}
	for _, p := range arq.PredefinicoesUsuario {
		ignorar("predefinicoes_usuario."+p.ID, "predefinições da pessoa são importadas numa versão futura")
	}
	sort.Slice(res.Ignorados, func(i, j int) bool { return res.Ignorados[i].Chave < res.Ignorados[j].Chave })

	if len(ps) == 0 {
		v, err := s.Config(ctx, "")
		if err != nil {
			return res, err
		}
		res.Versao = v.Versao
		if aplicar && versao != nil && *versao != v.Versao {
			return res, &ErroVersao{Atual: v.Versao, Valores: v}
		}
		res.Avisos = append(res.Avisos, "O arquivo não traz nenhum ajuste aplicável.")
		return res, nil
	}
	r, err := s.executar(ctx, "", versao, ps, api.ConfigLoteImport, aplicar)
	var inv *ErroInvalido
	if e, ok := err.(*ErroInvalido); ok {
		inv = e
	}
	if inv != nil {
		res.Invalidos = inv.Erros
		if v, e := s.Config(ctx, ""); e == nil {
			res.Versao = v.Versao
		}
		return res, nil
	}
	if err != nil {
		return res, err
	}
	res.Versao, res.Lote, res.Diferencas, res.Impacto = r.Versao, r.Lote, r.Diferencas, r.Impacto
	res.Aplicado = aplicar
	if len(res.Ignorados) > 0 {
		res.Avisos = append(res.Avisos, fmt.Sprintf("%d item(ns) do arquivo não foram aplicados; veja a lista.", len(res.Ignorados)))
	}
	return res, nil
}
