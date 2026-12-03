# Design

Referência viva: `docs/mockup-v9.html`. Dark primeiro, com tema claro por `prefers-color-scheme` e `data-theme`.

## Tokens (HSL, como no shadcn)
| Token | Escuro | Claro |
|---|---|---|
| background | 240 3% 7.5% | 240 4% 96.5% |
| card | 240 2% 12% | 0 0% 100% |
| muted | 240 2% 17.5% | 240 3% 94.5% |
| border | 240 2% 23% | 240 3% 88% |
| primary | 248 90% 78% | 248 62% 56% |
| run (ativa, valores em US$) | 152 55% 52% | 152 60% 30% |
| run-suave (US$ no rodapé da resposta; AA sobre card, background e muted) | 152 28% 60% | 152 38% 34% |
| wait (precisa de você) | 38 92% 60% | 32 90% 40% |
| wait-text (texto na cor wait; AA no claro) | 38 92% 60% | 32 90% 32% |
| done | 217 91% 68% | 217 80% 46% |
| err | 0 80% 70% | 0 70% 48% |
| idle (parada) | 240 2% 40% | 240 3% 62% |
| aviso (fundo de faixa informativa, plano 287) | 240 2% 19% | 240 3% 91% |
| aviso-borda (fio da faixa) | 240 2% 30% | 240 3% 78% |
| aviso-texto (texto da faixa e de aviso informativo) | 240 3% 88% | 240 4% 24% |
| controle (borda de campo, seletor e interruptor desligado; 3:1) | 240 2% 48% | 240 3% 50% |

## Superfícies por camada (plano 172)
A hierarquia vem do tom, não da borda. Quatro tokens, nos dois temas e nas paletas A e B; use só eles para fundos de estrutura (classes `bg-superficie-0..3`):
| Token | Papel | Escuro (A) | Claro (A) |
|---|---|---|---|
| superficie-0 | lateral e fundo da janela (um tom abaixo) | 240 3% 7.5% | 240 4% 94% |
| superficie-1 | coluna principal (conversa) | 240 2% 12% | 240 4% 97.5% |
| superficie-2 | compositor, cartões, popovers (um tom acima) | 240 2% 15.5% | 0 0% 100% |
| superficie-3 | hover e sessão selecionada | 240 2% 20% | 240 3% 90% |

## Contraste e camadas no escuro (plano 267, estilo ChatGPT)
Antes tudo era quase preto (lateral 4%, conversa 7%, selecionado 14%: razões de luminância 1,05 entre lateral e conversa). Agora, na paleta A escura: lateral 7,5% → conversa 12% → compositor/cartões 15,5% → hover e selecionado 20%; `muted` 17,5%, `border` 23%, texto secundário (`muted-foreground`) 240 4% 70% (era 60%) e texto principal 240 5% 95%. Primary 248 90% 78% e as cores de estado (`run-suave`, `done`, `err`) subiram 2 a 4 pontos de luminosidade, sem mudar matiz, para manter 4,5:1 sobre as superfícies mais claras. O tema claro não mudou. Medido (razão WCAG, pior caso entre superficie-0..3 e muted): foreground 11,6 · muted-foreground 5,9 · primary 5,0 · run 6,1 · run-suave 5,6 · wait 7,0 · err 4,6 · done 4,7; primary-foreground sobre primary 7,2. Paleta B escura: foreground 9,9 · muted-foreground 5,9 · primary 5,5 · run 5,6 · err 5,1 · done 5,0. As bordas são divisórias decorativas (1,4 a 1,6:1 sobre as superfícies); o que identifica cartão, campo e item selecionado é o tom da camada (selecionado 1,44:1 sobre a lateral, mais um fio de 1 px do `foreground` a 10%), como no ChatGPT. Tipografia: lista de sessões com título 15 px, detalhes 13 px, custo 12 px; conversa 16,5 px/1,7 (assistente) e 16 px (mensagem do usuário); compositor 16 px; botões do compositor 14 px.

## Paleta cinza e avisos neutros (plano 287)
Pedido do dono: "um pouco mais de cinza, tudo" e "avisos em laranja são feios". Regras:
- **Cinza neutro no app inteiro.** A saturação das superfícies, do `border` e do `muted-foreground` caiu de 4 a 8% para 2 a 4% (matiz 240 mantido; a paleta B continua a neutra quente). A escala de camadas e a ordem de luminosidade não mudaram.
- **Roxo (`primary`) só na ação primária**: botão primário, interruptor ligado, marca do app e anel de foco. Selecionado, link, etiqueta "Alterado", realce de busca, ícone de pasta e cartões escolhidos viraram `foreground`/`muted` (selecionado = `border-foreground/50 bg-muted`).
- **Faixa informativa = um token só**: `aviso` (fundo), `aviso-borda` (fio) e `aviso-texto` (texto). Classes `bg-aviso border-aviso-borda text-aviso-texto`. Vale para faixa acima do compositor, "Há uma pergunta aberta acima", daemon fora do ar, versão nova, dreno, hooks silenciosos, avisos de diálogos, notas de terminal/anexo e linhas de aviso em texto (deploy, conectores, modelos, cota).
- **Rodapé do turno** (Interrompido · tempo · tokens · US$) fica todo em `muted-foreground`, inclusive o custo; só "Terminou com erro" usa `err`.
- **`wait` (âmbar) fica só para estado**: ponto "precisa de você", anel de sessão a decidir, medidor de cota/contexto, nível de risco médio, selo "pendente". `wait-text` já não aparece em faixa nem em texto de aviso.
- **`controle`**: borda de campo de busca, seletor, campos de ajuste, interruptor desligado e botão `outline` (componente de interface precisa de 3:1, WCAG 1.4.11). O `border` comum continua divisor decorativo.
- Medido (razão WCAG, `theme.test.ts`): `aviso-texto` sobre o fundo da faixa 10,0 (escuro) e 9,0 (claro); sobre as superfícies, no mínimo 8,9; `controle` sobre campo e superfícies 3,2 a 4,2 (A) e 3,1 a 3,9 (B).

| Par (paleta A) | Escuro | Claro | Mínimo |
|---|---|---|---|
| aviso-texto sobre aviso | 10,0 | 9,0 | 4,5 |
| aviso-texto sobre superfícies 0..3 e muted (pior) | 9,6 | 8,9 | 4,5 |
| foreground sobre superfícies (pior) | 11,4 | 14,4 | 4,5 |
| muted-foreground sobre superfícies (pior) | 6,0 | 4,7 | 4,5 |
| controle sobre campo (background) | 4,2 | 3,8 | 3,0 |
| controle sobre superficie-2 | 3,4 | 4,1 | 3,0 |
| primary (texto e anel) sobre superfícies (pior) | 5,0 | 5,0 | 4,5 / 3,0 |

## Padrões
- Minimalista (plano 86, ajuste de layout do João Stival): barra lateral de ícones (76 px) no lugar da barra do topo; painéis de ponta a ponta, separados por linhas de 1 px (sem cartões flutuantes); colunas laterais de 320 px (Sessões) e 300 px (Executoras), com limite de 50% da janela e centro mínimo de 360 px (plano 267); sombra só em diálogo e no botão primário.
- Perfis: cada conta tem foto, nome de exibição, cor e bio (localStorage `podium.perfis.v1`, só no dispositivo, nada vai ao daemon). O topo da barra lateral mostra o perfil ativo e abre a janela Perfis; os cartões de sessão mostram o mini avatar da conta.
- Pasta do projeto: navegador (trilha clicável, subir, subpastas, "Nova pasta") sobre o campo com autocompletar; pasta nova é criada só ao abrir a sessão.
- Contraste (plano 86, C): todo texto (foreground, muted, run, run-suave, wait-text, err, done, primary) tem 4,5:1 sobre card, background e muted, nos dois temas (`theme.test.ts`). O `run` do claro caiu de 32% para 30% de luminosidade porque, com as colunas sobre o background, ficava em 4,3:1.
- Menus do compositor (plano 18): ícones em SVG inline estilo Lucide (sem dependência nova: são 7 glifos); cor só com significado, sem token novo. Permissões: Padrão escudo `muted-foreground`, Aceitar edições lápis `run`, Plano prancheta `done`, Auto brilho `primary`, Bypass raio `err` (o perigoso, com alerta na confirmação); o modo atual tem fundo tingido e ✓ na cor do modo. Esforço: medidor de 5 barras (`data-nivel` 1..5) em `done` (Baixo), `run` (Médio), `wait-text` (Alto), `err` (Extra e Máx); "Recomendado" em selo `run`; "usa mais dos limites" com ícone de alerta em `wait-text`. Modelos: ícone real do agente e uma linha por família (tabela única em `lib/modelos.ts`); turno em andamento: relógio em faixa `wait`. Contraste AA (≥ 4,5:1 sobre popover) já garantido pelos tokens existentes: escuro run 8,4, done ~7, wait 9,7, err 5,6, primary 6,3; claro run 5,3, wait-text 5,6, err 5,3, primary 6,2.
- Paleta B (plano 172, opção reversível `<html data-paleta="neutra">`, A é o padrão): neutra quente dessaturada. Escuro (valores do plano 267): superfícies 30 3% 10.5% / 40 3% 14% / 40 3% 17.5% / 40 3% 22%, muted 40 3% 19.5%, border 40 3% 26%, muted-foreground 40 6% 72%; primary 250 55% 79%; `run` 152 55% 54%, `err` 0 85% 76% e `done` 217 91% 73% mais claros para fechar 4,5:1 sobre superficie-3. Claro: superfícies 40 16% 92% / 40 20% 95% / 40 25% 98% / 40 12% 87%; `run` 152 65% 24%, `wait` 32 90% 26%, `err` 0 72% 40%, `done` 217 80% 38%, primary 250 45% 50%. Todo texto e cor de estado ≥ 4,5:1 sobre as quatro superfícies (126 casos em `theme.test.ts`). Para voltar a A, apagar os dois blocos `data-paleta` de `tokens.css`.
- Fonte Geist e Geist Mono. Texto base 13px.
- Componentes bem arredondados: botões e abas em pílula, cartões em 22px, itens em 16px.
- Valores em US$ alinhados à direita e na cor `run`.
- Estado por ponto colorido; nunca só por cor: sempre com texto ou ícone ao lado.
- Ícones reais dos agentes (Claude `#d97757`, OpenAI em `currentColor`), nunca desenhados à mão.
- Animações com GSAP, curtas (150 a 300 ms), respeitando `prefers-reduced-motion`.
- Foco visível em tudo; alvo de toque mínimo de 44 px no celular; sem rolagem horizontal da página.
- Layout: barra de telas à esquerda, depois orquestradoras, chat no centro, executoras à direita; ao expandir uma executora, a orquestradora vira tira vertical e o Chat é a última aba.
