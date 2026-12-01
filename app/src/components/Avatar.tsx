import { CORES_PERFIL, iniciais, type Perfil } from "@/lib/perfis";
import { cn } from "@/lib/cn";

/** Foto do perfil ou iniciais sobre a cor do perfil. Decorativo: o nome vai em texto ao lado (ou no aria-label de quem usa). */
export function Avatar({ perfil, nome, tamanho = 28, className }: { perfil: Perfil; nome: string; tamanho?: number; className?: string }) {
  const cor = CORES_PERFIL[perfil.cor] ?? CORES_PERFIL[0];
  const estilo = { width: tamanho, height: tamanho, fontSize: Math.max(9, Math.round(tamanho * 0.4)) };
  if (perfil.foto) {
    return <img src={perfil.foto} alt="" aria-hidden="true" style={estilo} className={cn("flex-none rounded-full object-cover", className)} />;
  }
  return (
    <span
      aria-hidden="true"
      style={{ ...estilo, background: `linear-gradient(135deg, hsl(${cor}), hsl(${cor} / 0.6))` }}
      className={cn("grid flex-none place-items-center rounded-full font-semibold leading-none text-white", className)}
    >
      {iniciais(perfil.nome || nome)}
    </span>
  );
}
