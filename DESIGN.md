# Design

Referência viva: `docs/mockup-v9.html`. Dark primeiro, com tema claro por `prefers-color-scheme` e `data-theme`.

## Tokens (HSL, como no shadcn)
| Token | Escuro | Claro |
|---|---|---|
| background | 240 6% 4% | 240 8% 96.5% |
| card | 240 5% 7% | 0 0% 100% |
| muted | 240 4% 12% | 240 6% 94.5% |
| border | 240 4% 14% | 240 6% 90% |
| primary | 248 90% 76% | 248 62% 56% |
| run (ativa, valores em US$) | 152 55% 52% | 152 60% 30% |
| run-suave (US$ no rodapé da resposta; AA sobre card, background e muted) | 152 28% 56% | 152 38% 34% |
| wait (precisa de você) | 38 92% 60% | 32 90% 40% |
| wait-text (texto na cor wait; AA no claro) | 38 92% 60% | 32 90% 32% |
| done | 217 91% 66% | 217 80% 46% |
| err | 0 80% 66% | 0 70% 48% |
| idle (parada) | 240 5% 40% | 240 5% 62% |

## Padrões
- Minimalista (plano 86, ajuste de layout do João Stival): barra lateral de ícones (76 px) no lugar da barra do topo; painéis de ponta a ponta, separados por linhas de 1 px (sem cartões flutuantes); colunas laterais de 280 px; sombra só em diálogo e no botão primário.
- Perfis: cada conta tem foto, nome de exibição, cor e bio (localStorage `podium.perfis.v1`, só no dispositivo, nada vai ao daemon). O topo da barra lateral mostra o perfil ativo e abre a janela Perfis; os cartões de sessão mostram o mini avatar da conta.
- Pasta do projeto: navegador (trilha clicável, subir, subpastas, "Nova pasta") sobre o campo com autocompletar; pasta nova é criada só ao abrir a sessão.
- Contraste (plano 86, C): todo texto (foreground, muted, run, run-suave, wait-text, err, done, primary) tem 4,5:1 sobre card, background e muted, nos dois temas (`theme.test.ts`). O `run` do claro caiu de 32% para 30% de luminosidade porque, com as colunas sobre o background, ficava em 4,3:1.
- Menus do compositor (plano 18): ícones em SVG inline estilo Lucide (sem dependência nova: são 7 glifos); cor só com significado, sem token novo. Permissões: Padrão escudo `muted-foreground`, Aceitar edições lápis `run`, Plano prancheta `done`, Auto brilho `primary`, Bypass raio `err` (o perigoso, com alerta na confirmação); o modo atual tem fundo tingido e ✓ na cor do modo. Esforço: medidor de 5 barras (`data-nivel` 1..5) em `done` (Baixo), `run` (Médio), `wait-text` (Alto), `err` (Extra e Máx); "Recomendado" em selo `run`; "usa mais dos limites" com ícone de alerta em `wait-text`. Modelos: ícone real do agente e uma linha por família (tabela única em `lib/modelos.ts`); turno em andamento: relógio em faixa `wait`. Contraste AA (≥ 4,5:1 sobre popover) já garantido pelos tokens existentes: escuro run 8,4, done ~7, wait 9,7, err 5,6, primary 6,3; claro run 5,3, wait-text 5,6, err 5,3, primary 6,2.
- Fonte Geist e Geist Mono. Texto base 13px.
- Componentes bem arredondados: botões e abas em pílula, cartões em 22px, itens em 16px.
- Valores em US$ alinhados à direita e na cor `run`.
- Estado por ponto colorido; nunca só por cor: sempre com texto ou ícone ao lado.
- Ícones reais dos agentes (Claude `#d97757`, OpenAI em `currentColor`), nunca desenhados à mão.
- Animações com GSAP, curtas (150 a 300 ms), respeitando `prefers-reduced-motion`.
- Foco visível em tudo; alvo de toque mínimo de 44 px no celular; sem rolagem horizontal da página.
- Layout: barra de telas à esquerda, depois orquestradoras, chat no centro, executoras à direita; ao expandir uma executora, a orquestradora vira tira vertical e o Chat é a última aba.
