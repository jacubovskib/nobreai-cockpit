// Destaque do terminal selecionado (tile da grade, aba do painel, item da
// lista do modo foco). Usa o contorno, um canal só dele: a borda fica com a
// cor do espaço e do estado, e o brilho de "aguardando" usa a sombra. Assim o
// selecionado aparece com qualquer estado. As regras estão em tokens.css.
// inset: contorno para dentro, no tile, que recorta o que pinta fora da caixa.
export function selectedClass(on: boolean, inset = false, ...others: (string | undefined)[]): string | undefined {
  const cls = [...others, on ? (inset ? 'term-selected term-selected-inset' : 'term-selected') : undefined].filter(Boolean)
  return cls.length > 0 ? cls.join(' ') : undefined
}
