import { useEffect, useRef, useState } from "react";
import type { ConsumoAjustes } from "@contrato/types";
import { Api, ApiError, type DaemonConfig } from "@/lib/api";
import { Modal } from "./Modal";
import { Button } from "./ui";

const TOL_MIN = 1;
const TOL_MAX = 1.5;
const TETO_MIN = 100_000;
const TETO_MAX = 1_000_000;

/** Ajustes globais de consumo (plano 59A): tolerância do orçamento e teto de contexto da rotação. */
export function ConsumoDialog({ cfg, onClose }: { cfg: DaemonConfig; onClose: () => void }) {
  const [atual, setAtual] = useState<ConsumoAjustes | null>(null);
  const [tol, setTol] = useState("");
  const [teto, setTeto] = useState("");
  const [erro, setErro] = useState("");
  const [gravando, setGravando] = useState(false);
  const vivo = useRef(true);

  useEffect(() => {
    vivo.current = true;
    new Api(cfg)
      .getConsumo()
      .then((a) => {
        if (!vivo.current) return;
        setAtual(a);
        setTol(String(a.budget_tolerance).replace(".", ","));
        setTeto(String(a.context_ceiling));
      })
      .catch((e) => {
        if (!vivo.current) return;
        setErro(e instanceof ApiError && (e.status === 404 || e.status === 501) ? "O daemon em uso é anterior a este ajuste: reinicie o podiumd quando não houver sessão viva." : (e as Error).message);
      });
    return () => {
      vivo.current = false;
    };
  }, [cfg]);

  const tolN = Number(tol.replace(",", "."));
  const tetoN = Number(teto);
  const tolOk = Number.isFinite(tolN) && tolN >= TOL_MIN && tolN <= TOL_MAX;
  const tetoOk = Number.isInteger(tetoN) && tetoN >= TETO_MIN && tetoN <= TETO_MAX;
  const mudou = !!atual && (tolN !== atual.budget_tolerance || tetoN !== atual.context_ceiling);
  const falta = !atual ? "" : !tolOk ? "A tolerância fica entre 1 e 1,5." : !tetoOk ? "O teto de contexto fica entre 100 mil e 1 milhão de tokens." : "";

  async function salvar() {
    setGravando(true);
    setErro("");
    try {
      const a = await new Api(cfg).setConsumo({ budget_tolerance: tolN, context_ceiling: tetoN });
      if (vivo.current) {
        setAtual(a);
        onClose();
      }
    } catch (e) {
      if (vivo.current) setErro((e as Error).message || "Não consegui gravar.");
    } finally {
      if (vivo.current) setGravando(false);
    }
  }

  const campo = "mt-1 h-9 w-full rounded-full border border-border bg-muted px-4 text-foreground";
  return (
    <Modal
      titulo="Consumo"
      tamanho="md"
      icone="info"
      descricao="Limites que valem para todas as sessões."
      onClose={onClose}
      bloqueado={gravando}
      aviso={falta || undefined}
      esquerda={<Button variant="ghost" onClick={onClose}>Cancelar</Button>}
      direita={
        <Button variant="primary" disabled={!atual || !!falta || !mudou} carregando={gravando} onClick={() => void salvar()}>
          Salvar
        </Button>
      }
    >
      <div className="flex flex-col gap-3">
        <label className="text-[12px] text-muted-foreground">
          Tolerância do orçamento (1 a 1,5)
          <input value={tol} onChange={(e) => setTol(e.target.value)} inputMode="decimal" disabled={!atual} className={campo} />
          <span className="mt-1 block text-[11px]">Quanto acima do orçamento definido pelo dono a orquestradora pode subir o de uma executora sozinha. 1 = não pode subir.</span>
        </label>
        <label className="text-[12px] text-muted-foreground">
          Teto de contexto para rotação (tokens)
          <input value={teto} onChange={(e) => setTeto(e.target.value)} inputMode="numeric" disabled={!atual} className={campo} />
          <span className="mt-1 block text-[11px]">Passou disso, a sessão recebe a ordem de gravar o estado em arquivo e parar. De 100 mil a 1 milhão; padrão 150 mil.</span>
        </label>
        {erro && <p role="alert" className="text-err">{erro}</p>}
      </div>
    </Modal>
  );
}
