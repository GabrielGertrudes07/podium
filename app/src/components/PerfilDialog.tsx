import { useRef, useState, type ClipboardEvent, type DragEvent } from "react";
import type { Account } from "@contrato/types";
import { Modal } from "./Modal";
import { Avatar } from "./Avatar";
import { Button } from "./ui";
import { cn } from "@/lib/cn";
import { CORES_PERFIL, atualizarPerfil, lerPerfis, perfilDe, salvarPerfis, type Perfis } from "@/lib/perfis";
import { arquivoParaFoto, exportarRecorte } from "@/lib/foto";
import type { ResultadoFoto } from "@/lib/config";
import { RecorteFoto } from "./RecorteFoto";

const NOME_COR = ["Violeta", "Azul", "Verde", "Âmbar", "Rosa", "Laranja"];

interface Props {
  contas: Account[];
  onClose: () => void;
  /** Injetáveis nos testes (jsdom não decodifica imagem nem tem canvas). */
  carregar?: (f: File) => Promise<ResultadoFoto>;
  exportar?: typeof exportarRecorte;
}

/** Perfis das contas: cada conta tem foto, nome de exibição, cor e bio. Fica só neste dispositivo. */
export function PerfilDialog({ contas, onClose, carregar = arquivoParaFoto, exportar }: Props) {
  const [perfis, setPerfis] = useState<Perfis>(() => lerPerfis());
  const [contaId, setContaId] = useState(() => perfis.ativo && contas.some((c) => c.id === perfis.ativo) ? perfis.ativo : contas[0]?.id ?? "");
  const [erro, setErro] = useState("");
  const [recortando, setRecortando] = useState<string | null>(null);
  const [soltando, setSoltando] = useState(false);
  const arquivo = useRef<HTMLInputElement>(null);
  const conta = contas.find((c) => c.id === contaId);
  const perfil = perfilDe(perfis, contaId);

  function gravar(p: Perfis) {
    if (salvarPerfis(p)) {
      setPerfis(p);
      setErro("");
    } else {
      setErro("Não consegui guardar. Tente uma foto menor.");
    }
  }
  const mudar = (m: Parameters<typeof atualizarPerfil>[2]) => gravar(atualizarPerfil(perfis, contaId, m));

  function abrirRecorte(r: ResultadoFoto) {
    if (r.ok) {
      setErro("");
      setRecortando(r.dataUrl);
    } else if (!r.cancelado) {
      setErro(r.erro || "Não consegui abrir essa imagem.");
    }
  }

  async function aoEscolherFoto(f: File | undefined) {
    if (!f) return;
    try {
      abrirRecorte(await carregar(f));
    } catch (e) {
      setErro((e as Error).message);
    }
  }

  /** No app do Mac: seletor nativo (Mídia › Fotos = biblioteca do iCloud, HEIC incluso). No navegador: seletor comum. */
  async function escolher() {
    const ponte = window.podium;
    if (ponte?.escolherFoto) {
      try {
        abrirRecorte(await ponte.escolherFoto());
      } catch {
        setErro("Não consegui abrir o seletor de fotos.");
      }
      return;
    }
    arquivo.current?.click();
  }

  function aoSoltar(e: DragEvent<HTMLDivElement>) {
    e.preventDefault();
    setSoltando(false);
    void aoEscolherFoto(Array.from(e.dataTransfer.files)[0]);
  }

  function aoColar(e: ClipboardEvent<HTMLDivElement>) {
    if (recortando) return;
    const f = Array.from(e.clipboardData.files).find((x) => x.type.startsWith("image/"));
    if (f) {
      e.preventDefault();
      void aoEscolherFoto(f);
    }
  }

  return (
    <Modal titulo="Perfis" descricao="Cada conta tem o seu perfil. Fica guardado só neste Mac." tamanho="lg" onClose={onClose} direita={<Button variant="primary" onClick={onClose}>Pronto</Button>}>
      {contas.length === 0 ? (
        <p className="py-6 text-center text-muted-foreground">Cadastre uma conta na aba Contas para criar um perfil.</p>
      ) : (
        <div className="flex flex-col gap-4 sm:flex-row">
          <div role="radiogroup" aria-label="Conta do perfil" className="flex flex-row flex-wrap gap-1 sm:w-[170px] sm:flex-none sm:flex-col sm:flex-nowrap">
            {contas.map((c) => {
              const on = c.id === contaId;
              const p = perfilDe(perfis, c.id);
              return (
                <button
                  key={c.id}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  onClick={() => setContaId(c.id)}
                  className={cn("flex min-w-0 items-center gap-2.5 px-2.5 py-2 text-left transition-colors", on ? "bg-muted text-foreground" : "text-muted-foreground hover:bg-muted/60 hover:text-foreground")}
                >
                  <Avatar perfil={p} nome={c.name} tamanho={26} />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] font-medium">{p.nome || c.name}</span>
                    <span className="block truncate text-[11px] text-muted-foreground">
                      {c.provider}
                      {perfis.ativo === c.id && " · ativo"}
                    </span>
                  </span>
                </button>
              );
            })}
          </div>

          {conta && recortando && (
            <div className="min-w-0 flex-1">
              <RecorteFoto
                key={recortando}
                src={recortando}
                exportar={exportar}
                onCancelar={() => setRecortando(null)}
                onAplicar={(foto) => {
                  mudar({ foto });
                  setRecortando(null);
                }}
              />
            </div>
          )}
          {conta && !recortando && (
            <div
              data-testid="perfil-editor"
              className={cn("relative min-w-0 flex-1 outline-none", soltando && "ring-2 ring-dashed ring-primary ring-offset-4 ring-offset-card")}
              onDragOver={(e) => {
                if (Array.from(e.dataTransfer.types).includes("Files")) {
                  e.preventDefault();
                  setSoltando(true);
                }
              }}
              onDragLeave={() => setSoltando(false)}
              onDrop={aoSoltar}
              onPaste={aoColar}
              tabIndex={-1}
            >
              <div className="flex items-center gap-4">
                <button
                  type="button"
                  onClick={() => void escolher()}
                  aria-label={perfil.foto ? "Trocar a foto" : "Escolher uma foto"}
                  className="group relative flex-none rounded-full"
                >
                  <Avatar perfil={perfil} nome={conta.name} tamanho={76} className="ring-2 ring-border transition-[filter] group-hover:brightness-75" />
                  <span aria-hidden="true" className="absolute inset-0 grid place-items-center rounded-full text-[11px] font-medium text-white opacity-0 transition-opacity group-hover:opacity-100">
                    {perfil.foto ? "Trocar" : "Foto"}
                  </span>
                </button>
                <input
                  ref={arquivo}
                  type="file"
                  accept="image/*,.heic,.heif"
                  className="hidden"
                  data-testid="perfil-arquivo"
                  onChange={(e) => {
                    void aoEscolherFoto(e.target.files?.[0]);
                    e.target.value = ""; // escolher a mesma foto de novo também abre o recorte
                  }}
                />
                <div className="min-w-0">
                  <p className="truncate text-[16px] font-semibold">{perfil.nome || conta.name}</p>
                  <p className="truncate text-[12px] text-muted-foreground">Conta {conta.name} · {conta.provider}</p>
                  <div className="mt-2 flex gap-1.5">
                    <Button variant="outline" className="rounded-none" onClick={() => void escolher()}>
                      {perfil.foto ? "Trocar foto" : "Escolher foto"}
                    </Button>
                    {perfil.foto && (
                      <>
                        <Button variant="ghost" className="rounded-none" onClick={() => setRecortando(perfil.foto)}>
                          Ajustar
                        </Button>
                        <Button variant="ghost" className="rounded-none" onClick={() => mudar({ foto: "" })}>
                          Remover
                        </Button>
                      </>
                    )}
                  </div>
                  <p className="mt-1.5 text-[11px] leading-snug text-muted-foreground">
                    Fotos do iCloud: no seletor, em Mídia › Fotos. Ou arraste do app Fotos ou cole com ⌘V.
                  </p>
                </div>
              </div>

              <label className="mt-4 block text-[12px] text-muted-foreground">
                Nome de exibição
                <input
                  value={perfil.nome}
                  maxLength={40}
                  placeholder={conta.name}
                  onChange={(e) => mudar({ nome: e.target.value })}
                  className="mt-1 h-9 w-full border border-border bg-muted px-3 text-[13px] text-foreground outline-none placeholder:text-muted-foreground focus-visible:border-primary"
                />
              </label>

              <label className="mt-3 block text-[12px] text-muted-foreground">
                Sobre (opcional)
                <textarea
                  value={perfil.bio}
                  maxLength={140}
                  rows={2}
                  placeholder="Ex.: conta do trabalho, projetos do cliente X"
                  onChange={(e) => mudar({ bio: e.target.value })}
                  className="mt-1 w-full resize-none border border-border bg-muted px-3 py-2 text-[13px] text-foreground outline-none placeholder:text-muted-foreground focus-visible:border-primary"
                />
              </label>

              <fieldset className="mt-3">
                <legend className="mb-1.5 text-[12px] text-muted-foreground">Cor</legend>
                <div role="radiogroup" aria-label="Cor do perfil" className="flex gap-2">
                  {CORES_PERFIL.map((c, i) => (
                    <button
                      key={c}
                      type="button"
                      role="radio"
                      aria-checked={perfil.cor === i}
                      aria-label={NOME_COR[i]}
                      onClick={() => mudar({ cor: i })}
                      style={{ background: `hsl(${c})` }}
                      className={cn("h-7 w-7 rounded-full transition-transform hover:scale-110", perfil.cor === i && "ring-2 ring-foreground ring-offset-2 ring-offset-card")}
                    />
                  ))}
                </div>
              </fieldset>

              <div className="mt-4 flex items-center gap-2 border-t border-border pt-3">
                {perfis.ativo === contaId ? (
                  <span className="text-[12px] text-run">✓ Este é o perfil ativo (aparece na barra lateral)</span>
                ) : (
                  <Button variant="outline" className="rounded-none" onClick={() => gravar({ ...perfis, ativo: contaId })}>
                    Usar como perfil ativo
                  </Button>
                )}
              </div>
              {erro && <p role="alert" className="mt-2 text-[12px] text-err">{erro}</p>}
            </div>
          )}
        </div>
      )}
    </Modal>
  );
}
