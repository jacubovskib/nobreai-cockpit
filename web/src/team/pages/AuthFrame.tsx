import type { FormEvent, InputHTMLAttributes, ReactNode } from 'react'
import '../styles/auth.css'

// Moldura das telas de entrada: fundo do tema, marca e o conteúdo centralizado.
// A marca não é título nem link, para o h1 da tela continuar sendo o único.
export function AuthFrame({ children }: { children: ReactNode }) {
  return (
    <main className="team-auth">
      <div className="team-auth-brand">
        <span aria-hidden="true" className="team-auth-mark">NT</span>
        <div className="team-auth-brand-info">
          <strong className="team-auth-brand-title">Nobre Teams</strong>
          <span className="team-auth-brand-sub">servidor do time</span>
        </div>
      </div>
      {children}
    </main>
  )
}

// Cartão com título e texto de apoio. Com onSubmit é um <form>; sem, uma <section>
// (label vira o nome acessível, como no cartão de dispositivo dentro da casca).
export function AuthCard({ title, lead, onSubmit, label, wide = false, children }: {
  title: string; lead?: ReactNode; onSubmit?: (e: FormEvent) => void; label?: string; wide?: boolean; children?: ReactNode
}) {
  const cls = `team-auth-card${wide ? ' team-auth-card-wide' : ''}`
  const body = (
    <>
      <div className="team-auth-head">
        <h1 className="team-auth-title">{title}</h1>
        {lead && <p className="team-auth-text">{lead}</p>}
      </div>
      {children}
    </>
  )
  return onSubmit
    ? <form onSubmit={onSubmit} className={cls} aria-label={label}>{body}</form>
    : <section className={cls} aria-label={label}>{body}</section>
}

// Campo com rótulo; hint é o texto de ajuda abaixo do campo.
export function AuthField({ id, label, hint, ...rest }: InputHTMLAttributes<HTMLInputElement> & { id: string; label: string; hint?: string }) {
  return (
    <div className="team-auth-field">
      <label className="team-field-label" htmlFor={id}>{label}</label>
      <input id={id} className="team-input" {...rest} />
      {hint && <span className="team-auth-hint">{hint}</span>}
    </div>
  )
}
