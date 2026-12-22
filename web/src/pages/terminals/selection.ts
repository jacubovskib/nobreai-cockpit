import type { CSSProperties } from 'react'

// Destaque do terminal selecionado (tile da grade, aba do painel, item da
// lista do modo foco). Usa o contorno, um canal só dele: a borda fica com a
// cor do espaço e do estado, e o brilho de "aguardando" usa a sombra. Assim o
// selecionado aparece com qualquer estado. O contorno é para dentro (offset
// negativo) porque o tile recorta o que pinta fora da própria caixa.
export const SELECTED_STYLE: CSSProperties = {
  outline: '2px solid var(--text, #e8eaee)',
  outlineOffset: -2,
}

export const selectedStyle = (on: boolean): CSSProperties => (on ? SELECTED_STYLE : {})
