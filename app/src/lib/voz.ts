// Plano 88 (G): ditado por voz. Grava o microfone, converte para WAV 16 kHz mono (o que o whisper.cpp lê) e entrega ao processo
// principal do Electron, que transcreve no próprio Mac. Sem Electron (navegador, celular) não há ditado: o botão some.
// PROVA DE VIABILIDADE (30/11, Electron 45.5): `webkitSpeechRecognition` existe mas falha no 1º start (erro "not-allowed"; sem a chave
// do Google ele nunca é confiável no Electron), então a Web Speech API NÃO serve aqui. Caminho escolhido: whisper.cpp local.
import type { EstadoVoz, ResultadoVoz } from "./config";

export const TAXA_WHISPER = 16_000;

/** WAV PCM 16 bits mono a partir de amostras float (-1..1). */
export function codificarWav(amostras: Float32Array, taxa: number = TAXA_WHISPER): Uint8Array {
  const dados = amostras.length * 2;
  const buf = new ArrayBuffer(44 + dados);
  const v = new DataView(buf);
  const txt = (o: number, s: string) => [...s].forEach((c, i) => v.setUint8(o + i, c.charCodeAt(0)));
  txt(0, "RIFF");
  v.setUint32(4, 36 + dados, true);
  txt(8, "WAVE");
  txt(12, "fmt ");
  v.setUint32(16, 16, true);
  v.setUint16(20, 1, true); // PCM
  v.setUint16(22, 1, true); // mono
  v.setUint32(24, taxa, true);
  v.setUint32(28, taxa * 2, true);
  v.setUint16(32, 2, true);
  v.setUint16(34, 16, true);
  txt(36, "data");
  v.setUint32(40, dados, true);
  for (let i = 0; i < amostras.length; i++) {
    const x = Math.max(-1, Math.min(1, amostras[i]));
    v.setInt16(44 + i * 2, x < 0 ? x * 0x8000 : x * 0x7fff, true);
  }
  return new Uint8Array(buf);
}

/** Reamostra por média simples de janelas (voz não precisa de filtro melhor; evita depender de OfflineAudioContext). */
export function reamostrar(amostras: Float32Array, de: number, para: number = TAXA_WHISPER): Float32Array {
  if (de === para) return amostras;
  const razao = de / para;
  const n = Math.floor(amostras.length / razao);
  const out = new Float32Array(n);
  for (let i = 0; i < n; i++) {
    const a = Math.floor(i * razao);
    const b = Math.min(amostras.length, Math.max(a + 1, Math.floor((i + 1) * razao)));
    let soma = 0;
    for (let j = a; j < b; j++) soma += amostras[j];
    out[i] = soma / (b - a);
  }
  return out;
}

export function ditadoNoApp(): boolean {
  return typeof window !== "undefined" && typeof window.podium?.vozTranscrever === "function";
}

export async function estadoDoDitado(): Promise<EstadoVoz | null> {
  try {
    return (await window.podium?.vozEstado?.()) ?? null;
  } catch {
    return null;
  }
}

/** Texto em português para cada motivo de o ditado não poder gravar. */
export function mensagemDeEstado(e: EstadoVoz): string {
  if (!e.ok) return `${e.ajuda}. Depois é só tocar no microfone de novo.`;
  if (e.microfone === "denied" || e.microfone === "restricted") return "O macOS bloqueou o microfone para o Podium. Libere em Ajustes do Sistema › Privacidade e Segurança › Microfone.";
  return "";
}

export interface Gravacao {
  /** Para de gravar e devolve o texto transcrito. */
  parar(): Promise<ResultadoVoz>;
  /** Descarta sem transcrever. */
  cancelar(): void;
}

/** Começa a gravar. Rejeita com mensagem em português se o microfone não abrir. */
export async function gravar(): Promise<Gravacao> {
  if (!navigator.mediaDevices?.getUserMedia) throw new Error("Este ambiente não tem acesso ao microfone.");
  if (window.podium?.vozMicrofone && !(await window.podium.vozMicrofone())) throw new Error("O macOS não liberou o microfone para o Podium. Libere em Ajustes do Sistema › Privacidade e Segurança › Microfone.");
  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true } });
  } catch {
    throw new Error("Não consegui abrir o microfone. Confira se ele está liberado e conectado.");
  }
  const ctx = new AudioContext();
  const fonte = ctx.createMediaStreamSource(stream);
  const pedacos: Float32Array[] = [];
  const proc = ctx.createScriptProcessor(4096, 1, 1);
  proc.onaudioprocess = (e) => pedacos.push(new Float32Array(e.inputBuffer.getChannelData(0)));
  fonte.connect(proc);
  proc.connect(ctx.destination);
  const encerrar = async () => {
    proc.disconnect();
    fonte.disconnect();
    stream.getTracks().forEach((t) => t.stop());
    const taxa = ctx.sampleRate;
    await ctx.close();
    return taxa;
  };
  return {
    cancelar: () => void encerrar(),
    parar: async () => {
      const taxa = await encerrar();
      const total = pedacos.reduce((n, p) => n + p.length, 0);
      if (total < taxa * 0.3) return { ok: false, erro: "Não ouvi nada. Segure o microfone um pouco mais e fale." };
      const tudo = new Float32Array(total);
      let o = 0;
      for (const p of pedacos) {
        tudo.set(p, o);
        o += p.length;
      }
      const wav = codificarWav(reamostrar(tudo, taxa));
      try {
        return (await window.podium?.vozTranscrever?.(wav)) ?? { ok: false, erro: "O ditado só funciona no app do Podium para Mac." };
      } catch {
        return { ok: false, erro: "Não consegui transcrever agora. Tente de novo." };
      }
    },
  };
}
