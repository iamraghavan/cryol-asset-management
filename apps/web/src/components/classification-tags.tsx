import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { Check, Plus, Tag, X } from 'lucide-react'
import { request } from '../lib/api'
import { ClassificationSelector } from './classification-selector'

const pattern = /^[a-z0-9][a-z0-9._:/-]{0,47}$/
export const splitTags = (value: string) => [...new Set(value.split(/[\s,]+/).filter(Boolean).map(tag => tag.toLowerCase()))].sort()

export function TagChips({ tags, inherited = false, limit }: { tags: string[]; inherited?: boolean; limit?: number }) {
  const values = [...new Set(tags)]
  return <span className="tag-chips">{values.slice(0, limit).map(tag => <span className={inherited ? 'tag-chip tag-chip-inherited' : 'tag-chip'} key={tag} title={inherited ? 'Inherited classification: ' + tag : tag}>{tag}</span>)}{limit && values.length > limit ? <span className="tag-chip tag-chip-more" title={values.slice(limit).join(', ')}>+{values.length - limit}</span> : null}</span>
}

export function TagInput({ value, onChange, label = 'Classification tags', onBlur }: { value: string[]; onChange: (tags: string[]) => void; label?: string; onBlur?: () => void }) {
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
  const [draft, setDraft] = useState('')
  const [error, setError] = useState('')
  const suggestions = useQuery({ queryKey: ['classifications'], queryFn: () => request<{ items: { tag: string }[] }>('/classification-tags'), retry: false, staleTime: 30_000 })
  const commit = (text = draft) => {
    const added = splitTags(text)
    const next = [...new Set([...value, ...added])].sort()
    if (next.length > 32 || added.some(tag => !pattern.test(tag))) { const message = 'Use up to 32 tags, each 1–48 letters, digits, dots, underscores, colons, slashes or hyphens.'; setError(message); input.current?.setCustomValidity(message); return false }
    onChange(next); setDraft(''); setError(''); input.current?.setCustomValidity(''); return true
  }
  return <div className="tag-input-field">
    <label htmlFor={id}>{label}</label>
    <ClassificationSelector selected={value} onSelect={tag => commit(tag)} />
    <div className={error ? 'tag-input tag-input-invalid' : 'tag-input'}>
      {value.map(tag => <span className="tag-chip" key={tag}>{tag}<button type="button" aria-label={'Remove tag ' + tag} onClick={() => onChange(value.filter(value => value !== tag))}><X size={12} /></button></span>)}
      <input ref={input} id={id} value={draft} maxLength={1600} placeholder={value.length ? 'Add another tag…' : 'e.g. type:laptop, department:finance'} aria-describedby={id + '-help'} aria-invalid={Boolean(error)} onChange={event => { setDraft(event.target.value); event.target.setCustomValidity(''); setError('') }} onBlur={() => { if (draft.trim()) commit(); onBlur?.() }} onKeyDown={event => {
        if (event.key === 'Enter' || event.key === ',') { event.preventDefault(); commit() }
        if (event.key === 'Backspace' && !draft && value.length) onChange(value.slice(0, -1))
      }} />
      {draft.trim() && <button type="button" className="icon-button" aria-label="Add classification tag" onMouseDown={event => event.preventDefault()} onClick={() => commit()}><Plus size={16} /></button>}
    </div>
    <small id={id + '-help'}>{error || 'Choose a category and value above, or type tags here and press Enter. New categories and tags are shared across modules.'}</small>
    {!!draft && <div className="tag-suggestions">{suggestions.data?.items.filter(item => !value.includes(item.tag) && item.tag.includes(draft.trim().toLowerCase())).slice(0, 5).map(item => <button type="button" key={item.tag} onMouseDown={event => event.preventDefault()} onClick={() => commit(item.tag)}><Tag size={12} />{item.tag}</button>)}</div>}
  </div>
}

export function ClassificationEditor({ tags = [], inheritedTags = [], revision, endpoint, canEdit, inheritedLabel = 'Inherited from linked asset and endpoint' }: { tags: string[]; inheritedTags?: string[]; revision: number; endpoint: string; canEdit: boolean; inheritedLabel?: string }) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState<string[]>([])
  const [editingRevision, setEditingRevision] = useState(revision)
  const [saved, setSaved] = useState(false)
  const client = useQueryClient()
  const save = useMutation({ mutationFn: () => request(endpoint, 'PATCH', { tags: draft, revision: editingRevision }), onSuccess: async () => {
    setEditing(false); setSaved(true)
    await Promise.all([client.invalidateQueries({ queryKey: ['agents'] }), client.invalidateQueries({ queryKey: ['peripherals'] }), client.invalidateQueries({ queryKey: ['classifications'] }), client.invalidateQueries({ queryKey: ['classification-options'] })])
  } })
  const inherited = inheritedTags.filter(tag => !tags.includes(tag))
  return <section className="classification-editor" aria-label="Classification">
    <div className="section-heading"><h3><Tag size={15} />Classification</h3>{canEdit && !editing && <button className="text-button" onClick={() => { setDraft(tags); setEditingRevision(revision); setEditing(true); setSaved(false); save.reset() }}>Edit tags</button>}</div>
    {!editing ? <>{tags.length ? <TagChips tags={tags} /> : <p className="muted">No device-specific tags.</p>}</> : <form onSubmit={event => { event.preventDefault(); save.mutate() }}><fieldset disabled={save.isPending}>
      <TagInput value={draft} onChange={setDraft} />
      {save.isError && <p role="alert" className="field-error">{save.error.message} <button type="button" onClick={() => { setDraft(tags); setEditingRevision(revision); save.reset() }}>Load latest tags</button></p>}
      <div className="row-actions"><button type="button" disabled={save.isPending} onClick={() => setEditing(false)}>Cancel</button><button className="button-primary" disabled={save.isPending}><Check size={14} />{save.isPending ? 'Saving…' : 'Save tags'}</button></div>
    </fieldset></form>}
    {!!inherited.length && <div className="inherited-tags"><small>{inheritedLabel}</small><TagChips tags={inherited} inherited /></div>}
    {saved && <p className="inline-success" role="status">Classification saved.</p>}
  </section>
}
