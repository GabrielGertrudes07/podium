// Modelos de agente da galeria "Novo agente" (plano 150). Só campos que o formulário já envia; o modelo de IA fica vazio de propósito
// (o formulário põe o padrão do catálogo). Quem nasce de um modelo entra em rascunho: só roda em teste até o dono ativar.
import type { FormFuncionario } from "@/lib/funcionarioForm";

export interface ModeloAgente {
  id: string;
  nome: string;
  /** Uma frase para o cartão da galeria. */
  descricao: string;
  /** Campos do formulário que o modelo preenche (o resto fica no padrão do tipo). */
  campos: Partial<FormFuncionario> & Pick<FormFuncionario, "tipo">;
  /** Frase curta das permissões, como o dono vai ler. */
  permissoes: string;
  /** O que a pessoa ainda precisa preencher ou conferir antes de ativar. */
  configurar: string[];
}

const UTEIS_8H = { modo: "uteis", hora: "08:00" } as const;

export const MODELOS_AGENTE: ModeloAgente[] = [
  {
    id: "novidades-ia",
    nome: "Novidades do mercado de IA",
    descricao: "Pesquisa na web o que saiu de novo sobre modelos e ferramentas de IA e lista só o que ainda não cobriu.",
    permissoes: "Lê a web (busca e leitura de páginas). Não lê o computador.",
    configurar: ["Confira as fontes que ele deve priorizar nas instruções.", "Escolha o modelo e a conta que paga a execução."],
    campos: {
      tipo: "leitor", nome: "Novidades do mercado de IA", papel: "Resume o que saiu hoje sobre IA.", perfil_leitura: "web", agenda: UTEIS_8H,
      instrucoes: "Pesquise o que saiu hoje sobre modelos e ferramentas de IA em fontes primárias (blogs oficiais, changelogs). Liste só o que for novo depois do cursor, em até 5 linhas por item, com o link; no caderno, guarde os assuntos já cobertos para não repetir.",
      teto_execucao_usd: "0.25", teto_mes_usd: "3",
    },
  },
  {
    id: "relatorio-dia",
    nome: "Relatório do dia de ontem",
    descricao: "Um script junta sessões, custos, PRs e commits do dia; o analista escreve o que andou, travou e custou.",
    permissoes: "Sem ferramentas: o modelo só lê a saída do script e escreve o relatório.",
    configurar: ["Confira se scripts/funcionarios/coleta-dia.sh existe na pasta de trabalho.", "Informe a pasta de trabalho (caminho completo do repositório)."],
    campos: {
      tipo: "analista", nome: "Relatório do dia", papel: "Conta o que aconteceu ontem.", comando_coleta: "scripts/funcionarios/coleta-dia.sh", agenda: { modo: "diaria", hora: "07:00" },
      instrucoes: "Escreva o relatório do dia em português: o que andou, o que travou, quanto custou. Sinalize em alertas o que fugiu do normal comparando com o caderno.",
      teto_execucao_usd: "0.10",
    },
  },
  {
    id: "revisor-projeto",
    nome: "Revisor de instruções de um projeto",
    descricao: "Lê o CLAUDE.md, a agenda e os documentos de planejamento de uma pasta e aponta contradições.",
    permissoes: "Lê só as pastas que você liberar. Não escreve, não roda comandos e não acessa a web.",
    configurar: ["Informe a pasta do projeto em “Pastas liberadas para leitura”.", "Escolha o modelo e a conta."],
    campos: {
      tipo: "leitor", nome: "Revisor do projeto", papel: "Aponta contradições nos documentos do projeto.", perfil_leitura: "local", agenda: { modo: "semana", dias: [1], hora: "08:00" },
      instrucoes: "Leia o CLAUDE.md, a agenda e os documentos de planejamento da pasta, aponte contradições entre eles e o que mudou desde o cursor.",
      teto_execucao_usd: "0.15", teto_mes_usd: "2",
    },
  },
  {
    id: "sistema-x",
    nome: "Saúde de um sistema (script + analista)",
    descricao: "Um script consulta a API ou o health do sistema; o analista compara com o dia anterior e destaca variações.",
    permissoes: "Sem ferramentas: o modelo só lê o que o seu script imprimir.",
    configurar: ["Escreva o comando que consulta o sistema (ex.: curl no health).", "Informe a pasta de trabalho.", "Escolha o modelo e a conta."],
    campos: {
      tipo: "analista", nome: "Saúde do sistema", papel: "Compara as métricas de hoje com as de ontem.", agenda: { modo: "horas", cada: 6 },
      instrucoes: "Compare as métricas da coleta com os valores do caderno (ontem) e destaque as variações relevantes. Guarde no caderno os valores de hoje. Use alertas só para o que exige atenção.",
      teto_execucao_usd: "0.05", teto_mes_usd: "2",
    },
  },
  {
    id: "revisar-prs",
    nome: "Revisar PRs abertos",
    descricao: "Lista os PRs abertos do repositório, diz o que está parado, sem revisão ou com checks falhando.",
    permissoes: "Sem ferramentas: o modelo só lê o que o script (gh pr list) imprimir.",
    configurar: ["Informe a pasta do repositório (onde o gh está autenticado).", "Confira o comando de coleta (usa o gh).", "Escolha o modelo e a conta."],
    campos: {
      tipo: "analista", nome: "PRs abertos", papel: "Mostra o que está esperando revisão.", agenda: { modo: "uteis", hora: "09:00" },
      comando_coleta: "gh pr list --state open --json number,title,author,updatedAt,isDraft,reviewDecision,statusCheckRollup",
      instrucoes: "Com a lista de PRs abertos, aponte os que estão parados há mais de 2 dias, sem revisão ou com checks falhando. Ordene por urgência, uma linha por PR, com o número. Guarde no caderno os PRs já avisados.",
      teto_execucao_usd: "0.10", teto_mes_usd: "2",
    },
  },
  {
    id: "vigiar-disco",
    nome: "Vigiar o disco",
    descricao: "Script sem IA e sem custo: confere o espaço livre e avisa quando o disco passa de 85%.",
    permissoes: "Só roda o comando de coleta. Não usa IA.",
    configurar: ["Ajuste o limite (85%) e o disco no comando, se precisar.", "A pasta de trabalho vem como /tmp; troque se o comando precisar de outra."],
    campos: {
      tipo: "script", nome: "Vigia do disco", papel: "Avisa quando o disco está enchendo.", agenda: { modo: "horas", cada: 6 }, pasta: "/tmp",
      comando_coleta: "df -Pk / | awk 'NR==2 { print \"Disco / em \" $5; exit ($5+0 >= 85 ? 4 : 0) }'",
      aviso: "so_alerta",
    },
  },
  {
    id: "triagem-issues",
    nome: "Triagem de issues",
    descricao: "Lê as issues novas, agrupa por assunto e sugere prioridade e quem deveria pegar.",
    permissoes: "Sem ferramentas: o modelo só lê o que o script (gh issue list) imprimir.",
    configurar: ["Informe a pasta do repositório (onde o gh está autenticado).", "Confira o comando de coleta (usa o gh).", "Escolha o modelo e a conta."],
    campos: {
      tipo: "analista", nome: "Triagem de issues", papel: "Prioriza as issues novas.", agenda: { modo: "uteis", hora: "08:30" },
      comando_coleta: "gh issue list --state open --limit 50 --json number,title,labels,createdAt,comments",
      instrucoes: "Considere só as issues posteriores ao cursor. Agrupe por assunto, sugira prioridade (alta, média, baixa) com uma frase de motivo e aponte duplicadas. Guarde no cursor o número da maior issue vista.",
      teto_execucao_usd: "0.10", teto_mes_usd: "2",
    },
  },
  {
    id: "pendencias-esquecidas",
    nome: "Pendências esquecidas",
    descricao: "Lê as anotações e planos de uma pasta e lembra o que ficou aberto há muito tempo.",
    permissoes: "Lê só as pastas que você liberar. Não escreve, não roda comandos e não acessa a web.",
    configurar: ["Informe a pasta das anotações em “Pastas liberadas para leitura”.", "Escolha o modelo e a conta."],
    campos: {
      tipo: "leitor", nome: "Pendências esquecidas", papel: "Lembra o que ficou aberto.", perfil_leitura: "local", agenda: { modo: "semana", dias: [5], hora: "16:00" },
      instrucoes: "Leia as anotações e os planos da pasta e liste as pendências abertas, da mais antiga para a mais nova, com o arquivo de origem. Não repita o que já está no caderno; guarde ali o que já foi lembrado.",
      teto_execucao_usd: "0.15", teto_mes_usd: "2",
    },
  },
];
