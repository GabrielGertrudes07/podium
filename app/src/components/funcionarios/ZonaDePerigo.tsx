import { useState } from "react";
import type { Funcionario } from "@contrato/types";
import type { Api } from "@/lib/api";
import { Button } from "../ui";
import { Modal } from "../Modal";
import { CLASSE_CAMPO } from "./Campo";

type PerigoApi = Pick<Api, "esquecerEstadoFuncionario" | "estadoFuncionario">;

const BOTAO = "border-err/60 text-err hover:bg-err/10 hover:text-err";

/** Ações que não têm volta, separadas do resto, cada uma explicada e com confirmação. */
export function ZonaDePerigo({ f, cursor, api, onEsquecido, onAposentado }: { f: Funcionario; cursor?: string; api: PerigoApi; onEsquecido: () => void; onAposentado: (f: Funcionario) => void }) {
  const [aberto, setAberto] = useState<"esquecer" | "aposentar" | null>(null);
  return (
    <section aria-label="Zona de perigo" className="flex flex-col gap-3 rounded-2xl border border-err/35 p-3">
      <h3 className="m-0 text-[11px] font-medium uppercase tracking-wider text-err">Zona de perigo</h3>
      <div className="flex flex-wrap items-center gap-3">
        <p className="m-0 min-w-[240px] flex-1 text-[12px] text-muted-foreground">
          <strong className="block text-[13px] text-foreground">Esquecer onde parou</strong>
          Ele guarda até onde já leu para não repetir o que viu. Esquecer faz a próxima execução recomeçar do início. Notas, caderno e histórico ficam.
          {!cursor && <span className="block">Nada guardado ainda.</span>}
        </p>
        <Button className={BOTAO} disabled={!cursor} onClick={() => setAberto("esquecer")}>Esquecer onde parou</Button>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <p className="m-0 min-w-[240px] flex-1 text-[12px] text-muted-foreground">
          <strong className="block text-[13px] text-foreground">Aposentar</strong>
          Definitivo: ele nunca mais roda e não se edita. O histórico fica. Para parar por um tempo, use Pausar.
        </p>
        <Button className={BOTAO} onClick={() => setAberto("aposentar")}>Aposentar</Button>
      </div>
      {aberto === "esquecer" && <EsquecerDialog f={f} cursor={cursor} api={api} onClose={() => setAberto(null)} onFeito={() => { setAberto(null); onEsquecido(); }} />}
      {aberto === "aposentar" && <AposentarDialog f={f} api={api} onClose={() => setAberto(null)} onFeito={(n) => { setAberto(null); onAposentado(n); }} />}
    </section>
  );
}

function EsquecerDialog({ f, cursor, api, onClose, onFeito }: { f: Funcionario; cursor?: string; api: PerigoApi; onClose: () => void; onFeito: () => void }) {
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  return (
    <Modal
      titulo="Esquecer onde parou?"
      descricao={`${f.nome} recomeça do início na próxima execução e pode repetir o que já tinha visto. Notas, caderno e histórico ficam.`}
      tamanho="sm"
      icone="perigo"
      destrutivo
      onClose={onClose}
      aviso={erro && <span className="text-err">{erro}</span>}
      esquerda={<Button onClick={onClose}>Cancelar</Button>}
      direita={
        <Button
          variant="danger"
          carregando={ocupado}
          onClick={() => {
            setOcupado(true);
            setErro("");
            api
              .esquecerEstadoFuncionario(f.id)
              .then(onFeito)
              .catch((e: Error) => setErro(e.message || "Não consegui esquecer onde parou."))
              .finally(() => setOcupado(false));
          }}
        >
          Esquecer
        </Button>
      }
    >
      {cursor ? (
        <p>
          Guardado agora: <code className="break-all rounded bg-superficie-3 px-1 font-mono text-[12px]">{cursor}</code>
        </p>
      ) : (
        <p>Não há nada guardado.</p>
      )}
    </Modal>
  );
}

function AposentarDialog({ f, api, onClose, onFeito }: { f: Funcionario; api: PerigoApi; onClose: () => void; onFeito: (f: Funcionario) => void }) {
  const [nome, setNome] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const confere = nome.trim() === f.nome;
  return (
    <Modal
      titulo={`Aposentar ${f.nome}?`}
      descricao="Definitivo: não dá para desfazer. Ele nunca mais roda e não se edita; o histórico fica."
      tamanho="sm"
      icone="perigo"
      destrutivo
      onClose={onClose}
      aviso={erro && <span className="text-err">{erro}</span>}
      esquerda={<Button onClick={onClose}>Cancelar</Button>}
      direita={
        <Button
          variant="danger"
          disabled={!confere}
          carregando={ocupado}
          onClick={() => {
            setOcupado(true);
            setErro("");
            api
              .estadoFuncionario(f.id, "aposentado")
              .then(onFeito)
              .catch((e: Error) => setErro(e.message || "Não consegui aposentar."))
              .finally(() => setOcupado(false));
          }}
        >
          Aposentar
        </Button>
      }
    >
      <label className="flex flex-col gap-1 text-[12px] text-muted-foreground">
        Digite “{f.nome}” para confirmar
        <input className={CLASSE_CAMPO} value={nome} onChange={(e) => setNome(e.target.value)} autoComplete="off" />
      </label>
    </Modal>
  );
}
