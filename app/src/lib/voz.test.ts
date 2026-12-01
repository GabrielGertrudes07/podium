import { describe, expect, it } from "vitest";
import { codificarWav, reamostrar, TAXA_WHISPER } from "./voz";

// Plano 88 (G): o whisper.cpp só lê WAV PCM 16 bits mono; um cabeçalho errado vira transcrição vazia sem erro.
describe("voz: WAV para o whisper", () => {
  it("cabeçalho RIFF/WAVE PCM mono 16 kHz de 16 bits e tamanho dos dados", () => {
    const wav = codificarWav(new Float32Array([0, 1, -1, 0.5]));
    const v = new DataView(wav.buffer);
    const txt = (o: number, n: number) => String.fromCharCode(...wav.slice(o, o + n));
    expect(txt(0, 4)).toBe("RIFF");
    expect(txt(8, 4)).toBe("WAVE");
    expect(txt(36, 4)).toBe("data");
    expect(v.getUint16(20, true)).toBe(1); // PCM
    expect(v.getUint16(22, true)).toBe(1); // mono
    expect(v.getUint32(24, true)).toBe(16000);
    expect(v.getUint16(34, true)).toBe(16);
    expect(v.getUint32(40, true)).toBe(8); // 4 amostras x 2 bytes
    expect(wav.length).toBe(44 + 8);
    expect(v.getUint32(4, true)).toBe(36 + 8);
    // amostras: 0, +máximo, -máximo, metade
    expect([v.getInt16(44, true), v.getInt16(46, true), v.getInt16(48, true), v.getInt16(50, true)]).toEqual([0, 32767, -32768, 16383]);
  });

  it("valor fora de -1..1 é cortado, não estoura", () => {
    const v = new DataView(codificarWav(new Float32Array([3, -3])).buffer);
    expect([v.getInt16(44, true), v.getInt16(46, true)]).toEqual([32767, -32768]);
  });

  it("reamostrar 48 kHz → 16 kHz tira 2 de cada 3 amostras (média por janela) e mantém a duração", () => {
    const entrada = new Float32Array(48000).fill(0.3);
    const saida = reamostrar(entrada, 48000);
    expect(saida.length).toBe(TAXA_WHISPER);
    expect(saida[0]).toBeCloseTo(0.3, 5);
    const janelas = reamostrar(new Float32Array([1, 2, 3, 4, 5, 6]), 48000, 16000);
    expect(Array.from(janelas)).toEqual([2, 5]);
  });

  it("mesma taxa devolve o mesmo vetor", () => {
    const a = new Float32Array([0.1, 0.2]);
    expect(reamostrar(a, 16000)).toBe(a);
  });
});
