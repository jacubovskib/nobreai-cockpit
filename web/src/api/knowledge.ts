import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ApiError, get, post } from './client'

// Os tipos do Second Brain, iguais aos JSON de internal/api/knowledge.go e
// internal/knowledge/service.go. Toda chave de query começa com 'knowledge':
// o kind 'knowledge' do stream invalida todas.

// KnowledgeConnection: site na forma https://host; state ok, token_recusado,
// sem_conexao ou sem_credencial. Nunca traz o token.
export interface KnowledgeConnection {
  site: string
  account: string
  state: 'ok' | 'token_recusado' | 'sem_conexao' | 'sem_credencial' | string
  since: string | null
}

// KnowledgeSweep: uma linha do registro das atualizações. scope '' = tudo;
// senão, o id do item.
export interface KnowledgeSweep {
  id: number
  scope: string
  status: 'rodando' | 'ok' | 'parcial' | 'erro' | 'sem_conexao' | 'sem_credencial' | string
  checked: number
  fetched: number
  added: number
  updated: number
  to_review: number
  removed: number
  error: string
  started_at: string
  finished_at: string | null
}

// GET /api/knowledge/status
export interface KnowledgeStatus {
  agent: string
  agent_bin: string
  installed: string[]
  kiro_asks: boolean
  connection: KnowledgeConnection
  last_sweep: KnowledgeSweep | null
  pages: number
  to_review: number
}

// Item da base. project_id null = todos os projetos.
export interface KnowledgeInterest {
  id: number
  source_id: number
  project_id: number | null
  kind: 'espaco' | 'arvore' | 'label' | 'pagina' | string
  value: string
  space_key: string
  origin: 'base' | 'link' | 'sugestao' | string
  status: 'ativo' | 'sugerido' | 'recusado' | string
  title: string
  reason: string
  page_count: number
  over_limit: number
  last_full_at: string | null
  last_error: string
  created_at: string
}

export type DocKind = 'adr' | 'reuniao' | 'spec' | 'regra' | 'externo' | 'card' | 'nota'
export type AgentVisibility = 'auto' | 'rag' | 'human'

export interface KnowledgeAutoLink {
  doc_id: number
  title: string
  score?: number
}

export interface KnowledgeConflict {
  doc_id: number
  title: string
  reason: string
}

export interface KnowledgeDocument {
  id: number
  source_id: number
  external_id: string
  title: string
  space_key: string
  url: string
  version: number
  modified_at: string
  status: 'verificado' | 'para_revisar' | 'recusado' | 'sumiu' | string
  review_reason: 'mudou_muito' | 'fora_da_base' | 'importado' | 'conflito' | 'destilado' | ''
  origin: 'base' | 'link' | 'busca' | 'native' | 'file' | 'repo_folder' | 'web_clip' | 'cockpit_card' | string
  ref_version: number | null
  pending_version: number | null
  truncated: boolean
  gone_at: string | null
  gone_reason: 'nao_existe' | 'sem_permissao' | ''
  fetched_at: string
  created_at: string
  blocks: number
  origins: string[]
  global: boolean
  project_ids: number[]
  // Só no detalhe (GET /documents/{id}) com versão pendente: quanto do texto
  // mudou desde a referência, em %; senão 0.
  change_pct: number
  // Second Brain 2.0
  doc_kind?: DocKind | string
  agent_visibility?: AgentVisibility | string
  path_glob?: string
  sync_scope?: 'local' | 'git_repo' | 'team' | string
  project_id?: number | null
  summary?: string
  body?: string
  origin_ref?: string
  tags?: string[]
  participants?: string[]
  decisions?: string[]
  cards?: string[]
  stale_note?: string
  used_sessions?: number
  used_cards?: number
  tokens?: number
  auto_links?: KnowledgeAutoLink[]
  conflict?: KnowledgeConflict | null
}

export interface KnowledgeRepoFolder {
  id: number
  project_id: number
  project_name: string
  rel_path: string
  enabled: boolean
  doc_count: number
  last_synced_at: string | null
  last_error: string
  created_at: string
}

export interface KnowledgeGraphNode {
  id: string
  node_type: 'doc' | 'memory' | 'project' | 'card'
  doc_id?: number
  memory_id?: number
  project_id?: number
  card_key?: string
  kind?: DocKind | string
  title: string
  origin?: string
  origin_ref?: string
  visibility?: AgentVisibility | string
  path_glob?: string
  summary?: string
  rule?: string
  do_text?: string
  project_name?: string
  tags?: string[]
  tokens?: number
  doc_count?: number
  used_sessions?: number
  used_cards?: number
  stale_note?: string
  updated_at?: string
}

export interface KnowledgeGraphEdge {
  id?: number
  source: string
  target: string
  kind: 'project' | 'relates_to' | 'supersedes' | 'card' | 'tag' | string
  label: string
}

export interface KnowledgeGraph {
  nodes: KnowledgeGraphNode[]
  edges: KnowledgeGraphEdge[]
}

export interface KnowledgeBriefing {
  scope_name: string
  total_items: number
  decisions: KnowledgeDocument[]
  meetings: KnowledgeDocument[]
  rules: { id: number; rule: string; do: string; category: string }[]
  doc_rules: KnowledgeDocument[]
  stale: KnowledgeDocument[]
  markdown: string
}

// Bloco com a linha pronta (line), como a paleta, o editor e as perguntas
// recebem: a web nunca monta o texto que vai ao agente.
export interface KnowledgeBlock {
  id: number
  document_id: number
  section_n: number
  section_path: string
  section_anchor: string
  ordinal: number
  text: string
  hash: string
  archived: boolean
  doc_title: string
  space_key: string
  url: string
  doc_status: string
  review_reason: string
  version: number
  line: string
}

// Bloco de GET /api/knowledge/documents/{id} (sem a linha pronta).
export type KnowledgeDocBlock = Omit<KnowledgeBlock, 'line'>

export interface KnowledgeDocumentDetail {
  document: KnowledgeDocument
  blocks: KnowledgeDocBlock[]
  pending: KnowledgeDocBlock[]
}

export interface KnowledgeAskCitation { n: number; block_id: number }

// Pergunta ao Second Brain. status buscando, pronta, erro ou cancelada; cost
// "12.340 tokens" ou, no Kiro, "0,04 crédito" ("" = não medido).
export interface KnowledgeAsk {
  id: number
  project_id: number | null
  question: string
  only_verified: boolean
  agent: string
  went_to_source: boolean
  status: 'buscando' | 'pronta' | 'erro' | 'cancelada' | string
  answer: string
  citations: KnowledgeAskCitation[]
  block_ids: number[]
  error: string
  cost: string
  started_at: string
  finished_at: string | null
}

// GET /api/knowledge/asks/{id}: block null = o bloco não existe mais.
export interface KnowledgeAskDetail {
  ask: KnowledgeAsk
  citations: { n: number; block: KnowledgeBlock | null }[]
  blocks: KnowledgeBlock[]
}

export interface KnowledgeSpace { key: string; name: string }
export interface KnowledgePage { id: string; title: string; space_key: string }

export interface KnowledgeDocFilter { status?: string; q?: string; project?: number | null }

// O estado não repete sozinho: um 503 (daemon sem o Second Brain) ou um 412
// (confluence.json aberto) não melhora com outra tentativa.
export const useKnowledgeStatus = () =>
  useQuery({ queryKey: ['knowledge', 'status'], queryFn: () => get<KnowledgeStatus>('/api/knowledge/status'), retry: false })

export const useKnowledgeInterests = () =>
  useQuery({ queryKey: ['knowledge', 'interests'], queryFn: () => get<KnowledgeInterest[]>('/api/knowledge/interests') })

// Os espaços e a busca por título vão ao Confluence e esperam na fila do
// daemon atrás da atualização (até 25 s). staleTime 'static': nem o stream
// (knowledge, config) nem a volta do foco os pedem de novo, só o refetch
// explícito; gcTime 0: o formulário reaberto lê de novo.
const confluenceLookup = { staleTime: 'static', gcTime: 0, retry: false } as const

// Os espaços, só com o formulário de espaço aberto.
export const useKnowledgeSpaces = (enabled: boolean) =>
  useQuery({ queryKey: ['knowledge', 'spaces'], queryFn: () => get<KnowledgeSpace[]>('/api/knowledge/spaces'), enabled, ...confluenceLookup })

// Até 10 páginas pelo título, para escolher a página com as filhas: só com o
// título enviado (não a cada tecla).
export const useKnowledgePages = (title: string) =>
  useQuery({
    queryKey: ['knowledge', 'pages', title],
    queryFn: () => get<KnowledgePage[]>(`/api/knowledge/pages?title=${encodeURIComponent(title)}`),
    enabled: title.trim() !== '',
    ...confluenceLookup,
  })

export const useKnowledgeSweeps = () =>
  useQuery({ queryKey: ['knowledge', 'sweeps'], queryFn: () => get<KnowledgeSweep[]>('/api/knowledge/sweeps') })

// Enquanto a busca nova chega, a lista do mesmo estado continua na tela (sem
// "Carregando…" a cada tecla). Outro estado não reaproveita a lista.
export const useKnowledgeDocuments = (filter: KnowledgeDocFilter) =>
  useQuery({
    queryKey: ['knowledge', 'documents', filter.status ?? '', filter.q ?? '', filter.project ?? null],
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[2] === (filter.status ?? '') ? prev : undefined),
    queryFn: () => {
      const q = new URLSearchParams()
      if (filter.status) q.set('status', filter.status)
      if (filter.q) q.set('q', filter.q)
      if (filter.project != null) q.set('project', String(filter.project))
      const s = q.toString()
      return get<KnowledgeDocument[]>(`/api/knowledge/documents${s ? `?${s}` : ''}`)
    },
  })

export const useKnowledgeDocument = (id: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'document', id],
    queryFn: () => get<KnowledgeDocumentDetail>(`/api/knowledge/documents/${id}`),
    enabled: id !== null,
  })

// Busca de blocos Verificados (até 20). Sem termo, nada a buscar.
export const useKnowledgeBlocks = (q: string, project: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'blocks', q, project],
    queryFn: () => {
      const p = new URLSearchParams({ q })
      if (project != null) p.set('project', String(project))
      return get<KnowledgeBlock[]>(`/api/knowledge/blocks?${p}`)
    },
    enabled: q.trim() !== '',
  })

export const useKnowledgeAsks = (limit = 30) =>
  useQuery({ queryKey: ['knowledge', 'asks', limit], queryFn: () => get<KnowledgeAsk[]>(`/api/knowledge/asks?limit=${limit}`) })

export const useKnowledgeAsk = (id: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'ask', id],
    queryFn: () => get<KnowledgeAskDetail>(`/api/knowledge/asks/${id}`),
    enabled: id !== null,
  })

// POST /api/knowledge/asks: 202 com o id e os blocos que a busca achou; a
// resposta chega pelo stream (knowledge), na leitura da pergunta.
export interface KnowledgeAskStarted { id: number; blocks: KnowledgeBlock[] }

// POST /api/knowledge/render: o texto que o agente lê (só os Verificados), os
// tokens estimados e os ids que ficaram de fora (Para revisar, arquivado…).
export interface KnowledgeRender { text: string; tokens: number; excluded: number[] }

// O pacote montado pelo daemon. É uma leitura (não grava nada), então vive
// como query: o stream (knowledge) a refaz, e o bloco arquivado em outra tela
// passa para excluded. Pacote vazio não pergunta nada. O resultado leva os
// ids pedidos: enquanto o novo chega, a tela sabe se o anterior (mantido)
// ainda é do mesmo pacote.
export const useKnowledgeRender = (name: string, ids: number[]) =>
  useQuery({
    queryKey: ['knowledge', 'render', name, ids],
    queryFn: async () => ({ ...(await post<KnowledgeRender>('/api/knowledge/render', { name, block_ids: ids })), block_ids: ids }),
    enabled: ids.length > 0,
    placeholderData: keepPreviousData,
  })

// ---- textos comuns ----

// knowledgeOff: o daemon não tem o Second Brain (modo demo).
export const knowledgeOff = (e: unknown) => e instanceof ApiError && e.status === 503

// siteHost tira o esquema e a barra final: o que a tela mostra e pede para
// digitar (o servidor aceita com ou sem https://).
export function siteHost(site: string): string {
  return site.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/+$/, '')
}

export const hhmm = (at: string) => new Date(at).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })

export const count = (n: number) => n.toLocaleString('pt-BR')

// pages: "1 página", "1.234 páginas".
export const pagesText = (n: number) => `${count(n)} ${n === 1 ? 'página' : 'páginas'}`

const KIND_LABEL: Record<string, string> = { espaco: 'Espaço', arvore: 'Página com as filhas', label: 'Label', pagina: 'Página' }

// interestKind: o tipo como a Base mostra; a página de link colado é "Link colado".
export function interestKind(it: { kind: string; origin: string }): string {
  if (it.kind === 'pagina' && it.origin === 'link') return 'Link colado'
  return KIND_LABEL[it.kind] ?? it.kind
}

// interestName: o nome do item, com o título quando há.
export function interestName(it: { kind: string; value: string; space_key: string; title?: string }): string {
  const title = it.title?.trim() ?? ''
  switch (it.kind) {
    case 'espaco':
      return title || it.value
    case 'label':
      return it.space_key ? `${it.value} em ${it.space_key}` : it.value
    default:
      return title || `página ${it.value}`
  }
}

// interestText: o item numa frase só ("espaço ENG", "página 12 e filhas",
// "label adr em OPS", "link colado (página 12)"), para o histórico.
export function interestText(it: { kind: string; value: string; space_key: string; origin: string; title?: string }): string {
  const name = interestName(it)
  switch (it.kind) {
    case 'espaco':
      return `espaço ${name}`
    case 'arvore':
      return `${name} e filhas`
    case 'label':
      return `label ${name}`
    case 'pagina':
      return it.origin === 'link' ? `link colado (${name})` : name
    default:
      return name
  }
}

// docLabel: "Espaço › Página", como a Curadoria e o Revisar mostram.
export const docLabel = (d: { space_key: string; title: string }) => (d.space_key ? `${d.space_key} › ${d.title}` : d.title)

// originLabel: a origem de uma página como a tela mostra. O Go manda o texto
// do item ("espaço ENG", "link colado"); o que não é link colado veio da base.
export const originLabel = (o: string) => (o === 'link colado' ? o : `da sua base: ${o}`)

const GONE_REASON: Record<string, string> = { nao_existe: 'a página não existe mais', sem_permissao: 'sem permissão para ler' }

// goneReason: o motivo de a página ter sumido da origem ('' sem motivo).
export const goneReason = (r: string) => GONE_REASON[r] ?? ''

const SWEEP_STATUS: Record<string, string> = {
  rodando: 'em andamento', ok: 'concluída', parcial: 'parcial', erro: 'erro', sem_conexao: 'sem conexão', sem_credencial: 'sem login',
}

export const useKnowledgeGraph = (projectId: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'graph', projectId ?? null],
    queryFn: () => get<KnowledgeGraph>(`/api/knowledge/graph${projectId != null ? `?project=${projectId}` : ''}`),
  })

export const useKnowledgeRepoFolders = (projectId: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'repo-folders', projectId ?? null],
    queryFn: () => get<KnowledgeRepoFolder[]>(`/api/knowledge/repo-folders${projectId != null ? `?project=${projectId}` : ''}`),
  })

export const useKnowledgeBriefing = (projectId: number | null, enabled: boolean) =>
  useQuery({
    queryKey: ['knowledge', 'briefing', projectId ?? null],
    queryFn: () => get<KnowledgeBriefing>(`/api/knowledge/briefing${projectId != null ? `?project=${projectId}` : ''}`),
    enabled,
  })

export interface KnowledgeThreadScopes {
  kinds?: string[]
  doc_ids?: number[]
  only_verified?: boolean
}

export interface KnowledgeThread {
  id: number
  project_id: number | null
  title: string
  agent: 'local' | 'claude' | 'codex' | 'kiro' | 'agy' | string
  scopes: KnowledgeThreadScopes
  message_count: number
  created_at: string
  updated_at: string
}

export interface KnowledgeThreadMessage {
  id: number
  thread_id: number
  role: 'user' | 'assistant'
  content: string
  citations: { n: number; block_id: number }[]
  block_ids: number[]
  agent: string
  cost: string
  status: string
  error: string
  created_at: string
}

export interface KnowledgeThreadDetail {
  thread: KnowledgeThread
  messages: KnowledgeThreadMessage[]
  blocks: Record<number, KnowledgeBlock>
}

export const useKnowledgeThreads = (projectId: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'threads', projectId ?? null],
    queryFn: () => get<KnowledgeThread[]>(`/api/knowledge/threads${projectId != null ? `?project=${projectId}` : ''}`),
  })

export const useKnowledgeThread = (id: number | null) =>
  useQuery({
    queryKey: ['knowledge', 'thread', id],
    queryFn: () => get<KnowledgeThreadDetail>(`/api/knowledge/threads/${id}`),
    enabled: id !== null,
  })

export const DOC_KIND_META: Record<string, { label: string; color: string; icon: string }> = {
  adr: { label: 'ADR / Decisão', color: '#3987e5', icon: '◆' },
  reuniao: { label: 'Reunião / Ata', color: '#199e70', icon: '🎙' },
  spec: { label: 'Spec / Plano', color: '#8b5cf6', icon: '◈' },
  regra: { label: 'Regra de Agente', color: '#f59e0b', icon: '⚡' },
  externo: { label: 'Doc Externo', color: '#06b6d4', icon: '↗' },
  card: { label: 'Decisão de Card', color: '#ec4899', icon: '#' },
  nota: { label: 'Nota', color: '#a0a7b4', icon: '✎' },
}

export const docKindMeta = (k?: string) => DOC_KIND_META[k ?? ''] ?? DOC_KIND_META.nota

export const sweepStatus = (s: string) => SWEEP_STATUS[s] ?? s
