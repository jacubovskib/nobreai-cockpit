import type { ReactNode } from 'react'

// Renderizador de Markdown leve e seguro (gera elementos React, sem dangerouslySetInnerHTML).
// Suporta títulos (#..####), parágrafos, negrito, itálico, código inline, links seguros,
// blocos de código (```), listas (ordenadas, com marcadores e tarefas), citações (>),
// divisores (---) e tabelas simples.

const SAFE_URL = /^(https?:\/\/|\/)/i

function renderInline(text: string): ReactNode[] {
  const out: ReactNode[] = []
  // Ordem: código inline, link [t](url), negrito **t**, itálico *t*
  const re = /`([^`]+)`|\[([^\]]+)\]\(([^)]+)\)|\*\*([^*]+)\*\*|__([^_]+)__|\*([^*]+)\*/g
  let last = 0
  let key = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) out.push(text.slice(last, m.index))
    if (m[1] != null) {
      out.push(<code key={key++} className="md-code">{m[1]}</code>)
    } else if (m[2] != null && m[3] != null) {
      const href = m[3].trim()
      if (SAFE_URL.test(href)) {
        out.push(
          <a key={key++} href={href} target={href.startsWith('/') ? undefined : '_blank'} rel="noreferrer">
            {m[2]}
          </a>,
        )
      } else {
        out.push(m[2])
      }
    } else if (m[4] != null || m[5] != null) {
      out.push(<strong key={key++}>{renderInline(m[4] ?? m[5])}</strong>)
    } else if (m[6] != null) {
      out.push(<em key={key++}>{renderInline(m[6])}</em>)
    }
    last = re.lastIndex
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

const isTableSep = (line: string) => /^\s*\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?\s*$/.test(line)
const splitTableRow = (line: string) =>
  line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim())

export function Markdown({ text }: { text: string }) {
  const lines = text.replace(/\r\n/g, '\n').split('\n')
  const blocks: ReactNode[] = []
  let i = 0
  let key = 0

  while (i < lines.length) {
    const line = lines[i]

    // Linha em branco
    if (line.trim() === '') {
      i++
      continue
    }

    // Bloco de código ```
    const fence = line.match(/^```(\S*)\s*$/)
    if (fence) {
      const codeLines: string[] = []
      i++
      while (i < lines.length && !/^```\s*$/.test(lines[i])) {
        codeLines.push(lines[i])
        i++
      }
      if (i < lines.length) i++
      blocks.push(
        <pre key={key++} className="md-pre mono">
          <code>{codeLines.join('\n')}</code>
        </pre>,
      )
      continue
    }

    // Divisor horizontal
    if (/^\s*([-*_])\1{2,}\s*$/.test(line)) {
      blocks.push(<hr key={key++} className="md-hr" />)
      i++
      continue
    }

    // Títulos #..####
    const heading = line.match(/^(#{1,4})\s+(.+)$/)
    if (heading) {
      const level = heading[1].length
      const content = renderInline(heading[2].trim())
      if (level === 1) blocks.push(<h3 key={key++} className="md-h1">{content}</h3>)
      else if (level === 2) blocks.push(<h4 key={key++} className="md-h2">{content}</h4>)
      else if (level === 3) blocks.push(<h5 key={key++} className="md-h3">{content}</h5>)
      else blocks.push(<h6 key={key++} className="md-h4">{content}</h6>)
      i++
      continue
    }

    // Citação >
    if (/^\s*>\s?/.test(line)) {
      const quoteLines: string[] = []
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^\s*>\s?/, ''))
        i++
      }
      blocks.push(
        <blockquote key={key++} className="md-quote">
          {quoteLines.map((ql, qi) => (
            <p key={qi}>{renderInline(ql)}</p>
          ))}
        </blockquote>,
      )
      continue
    }

    // Tabela GFM
    if (line.includes('|') && i + 1 < lines.length && isTableSep(lines[i + 1])) {
      const headers = splitTableRow(line)
      i += 2
      const rows: string[][] = []
      while (i < lines.length && lines[i].includes('|') && lines[i].trim() !== '') {
        rows.push(splitTableRow(lines[i]))
        i++
      }
      blocks.push(
        <div key={key++} className="md-table-wrap">
          <table className="md-table">
            <thead>
              <tr>{headers.map((h, hi) => <th key={hi}>{renderInline(h)}</th>)}</tr>
            </thead>
            <tbody>
              {rows.map((r, ri) => (
                <tr key={ri}>{r.map((cell, ci) => <td key={ci}>{renderInline(cell)}</td>)}</tr>
              ))}
            </tbody>
          </table>
        </div>,
      )
      continue
    }

    // Lista não ordenada (- ou *)
    if (/^\s*[-*]\s+/.test(line)) {
      const items: ReactNode[] = []
      let ik = 0
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
        const raw = lines[i].replace(/^\s*[-*]\s+/, '')
        const task = raw.match(/^\[( |x|X)\]\s+(.*)$/)
        if (task) {
          const checked = task[1].toLowerCase() === 'x'
          items.push(
            <li key={ik++} className="md-task">
              <span aria-hidden="true" style={{ color: checked ? 'var(--ok)' : 'var(--text-2)', marginRight: 6 }}>
                {checked ? '✓' : '○'}
              </span>
              <span style={{ textDecoration: checked ? 'line-through' : undefined, color: checked ? 'var(--text-2)' : undefined }}>
                {renderInline(task[2])}
              </span>
            </li>,
          )
        } else {
          items.push(<li key={ik++}>{renderInline(raw)}</li>)
        }
        i++
      }
      blocks.push(<ul key={key++} className="md-ul">{items}</ul>)
      continue
    }

    // Lista ordenada (1. )
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: ReactNode[] = []
      let ik = 0
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(<li key={ik++}>{renderInline(lines[i].replace(/^\s*\d+\.\s+/, ''))}</li>)
        i++
      }
      blocks.push(<ol key={key++} className="md-ol">{items}</ol>)
      continue
    }

    // Parágrafo (agrupa linhas contínuas de texto normal)
    // A linha atual sempre entra: sem isso, algo como "## " vazio não avançaria.
    const para: string[] = [line]
    i++
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !/^```/.test(lines[i]) &&
      !/^#{1,4}\s+/.test(lines[i]) &&
      !/^\s*[-*]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i]) &&
      !/^\s*>\s?/.test(lines[i]) &&
      !/^\s*([-*_])\1{2,}\s*$/.test(lines[i])
    ) {
      para.push(lines[i])
      i++
    }
    blocks.push(
      <p key={key++} className="md-p">
        {para.map((pl, pi) => (
          <span key={pi}>
            {pi > 0 && <br />}
            {renderInline(pl)}
          </span>
        ))}
      </p>,
    )
  }

  return <div className="md">{blocks}</div>
}
