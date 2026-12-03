import { count } from '../../api/knowledge'

// Ajudantes da resposta do Pergunte: os marcadores [n], as palavras da
// pergunta destacadas nos blocos e o tamanho do pacote. Só devolvem pedaços
// de texto: a tela monta os nós, nunca HTML.

export type AnswerPart = { text: string } | { n: number }

// splitCitations corta a resposta nos marcadores [k]. Só vira marcador o k
// que está nas citações (ns); o resto, inclusive [k] sem citação, fica texto.
// Nunca devolve pedaço de texto vazio.
export function splitCitations(text: string, ns: number[]): AnswerPart[] {
  const valid = new Set(ns)
  const out: AnswerPart[] = []
  let buf = ''
  let last = 0
  for (const m of text.matchAll(/\[(\d+)\]/g)) {
    const n = Number(m[1])
    if (!valid.has(n)) continue
    buf += text.slice(last, m.index)
    if (buf) out.push({ text: buf })
    buf = ''
    out.push({ n })
    last = m.index + m[0].length
  }
  buf += text.slice(last)
  if (buf) out.push({ text: buf })
  return out
}

// fold tira os acentos e as maiúsculas de uma palavra.
const fold = (w: string) => w.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

const WORD = /[\p{L}\p{N}]+/gu

// highlightWords marca no texto as palavras da pergunta, sem diferenciar
// maiúsculas nem acentos. Contam as palavras da pergunta com 3 letras ou
// mais; a palavra do texto que começa com uma delas é destacada ("deploys"
// pela pergunta "deploy"). Cada palavra é dobrada sozinha, então os cortes
// caem no texto original.
export function highlightWords(text: string, question: string): Array<{ text: string; hit: boolean }> {
  const words = [...new Set(Array.from(question.matchAll(WORD), (m) => fold(m[0])).filter((w) => w.length >= 3))]
  const out: Array<{ text: string; hit: boolean }> = []
  const push = (s: string, hit: boolean) => {
    if (!s) return
    const prev = out[out.length - 1]
    if (prev && prev.hit === hit) prev.text += s
    else out.push({ text: s, hit })
  }
  let last = 0
  if (words.length > 0) {
    for (const m of text.matchAll(WORD)) {
      const w = fold(m[0])
      if (!words.some((q) => w.startsWith(q))) continue
      push(text.slice(last, m.index), false)
      push(m[0], true)
      last = m.index + m[0].length
    }
  }
  push(text.slice(last), false)
  return out
}

// tokensLabel: "~12.340 tokens".
export const tokensLabel = (n: number) => `~${count(n)} ${n === 1 ? 'token' : 'tokens'}`
