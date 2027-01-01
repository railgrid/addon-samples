import DOMPurify from 'dompurify'
import { marked } from 'marked'

const WIKI_LINK_RE = /\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g
const HEADING_RE = /^(#{1,4})\s+(.+?)\s*#*\s*$/gm

export interface TocHeading {
  id: string
  level: number
  text: string
}

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function slugHeading(text: string, seen: Map<string, number>): string {
  const plain = text
    .replace(/\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g, (_m, target: string, label?: string) => (label ?? target).trim())
    .replace(/[`*_~]/g, '')
    .trim()
  const base =
    plain
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'section'
  const count = seen.get(base) ?? 0
  seen.set(base, count + 1)
  return count === 0 ? `wk-h-${base}` : `wk-h-${base}-${count}`
}

/**
 * Extracts heading entries (h1–h4) from Markdown while skipping fenced code blocks,
 * producing deterministic IDs matching renderWikiMarkdown.
 */
export function extractHeadings(markdown: string | undefined): TocHeading[] {
  const src = (markdown ?? '').replace(/\r\n/g, '\n')
  if (!src.trim()) return []
  const stripped = src.replace(/```[\s\S]*?```/g, '')
  const seen = new Map<string, number>()
  const out: TocHeading[] = []
  HEADING_RE.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = HEADING_RE.exec(stripped)) !== null) {
    const level = match[1].length
    const raw = match[2]
      .replace(/\[\[([^\]|]+)(?:\|([^\]]+))?\]\]/g, (_m, target: string, label?: string) => (label ?? target).trim())
      .replace(/[`*_~]/g, '')
      .trim()
    if (!raw) continue
    out.push({ id: slugHeading(match[2], seen), level, text: raw })
  }
  return out
}

/**
 * Renders Markdown safely for display in the console using marked + DOMPurify.
 * Converts [[page-name]] and [[page-name|Label]] references into internal links
 * carrying data-wiki-link attributes for SPA navigation, and assigns deterministic
 * IDs to headings for Table of Contents jumping.
 */
export function renderWikiMarkdown(markdown: string | undefined): string {
  const src = markdown ?? ''
  if (!src.trim()) return ''

  const withLinks = src.replace(WIKI_LINK_RE, (_full, rawTarget: string, rawLabel?: string) => {
    const target = rawTarget.trim()
    if (!target) return ''
    const label = (rawLabel ?? target).trim()
    return `<a class="wk-wikilink" href="#wiki:${encodeURIComponent(target)}" data-wiki-link="${escapeHtml(target)}">${escapeHtml(label)}</a>`
  })

  const rawHtml = marked.parse(withLinks, { async: false, gfm: true, breaks: false }) as string
  const clean = DOMPurify.sanitize(rawHtml, {
    ADD_ATTR: ['data-wiki-link', 'id'],
  })

  if (typeof DOMParser === 'undefined') {
    return clean
  }
  const parser = new DOMParser()
  const doc = parser.parseFromString(clean, 'text/html')
  const seen = new Map<string, number>()
  doc.querySelectorAll('h1, h2, h3, h4').forEach(el => {
    const text = (el.textContent ?? '').trim()
    if (!text) return
    el.setAttribute('id', slugHeading(text, seen))
  })
  return doc.body.innerHTML
}

/**
 * Sanitizes PostgreSQL ts_headline HTML snippets, allowing only <mark> tags.
 */
export function sanitizeSnippet(snippet: string | undefined): string {
  if (!snippet) return ''
  return DOMPurify.sanitize(snippet, {
    ALLOWED_TAGS: ['mark'],
    ALLOWED_ATTR: [],
  })
}
