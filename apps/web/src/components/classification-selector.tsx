import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Plus } from 'lucide-react'
import { RequestError, request } from '../lib/api'

type Option = { tag: string; value: string; label: string }
type Category = { code: string; label: string; options: Option[] }
const slug = (value: string) => value.toLowerCase().trim().replace(/[^a-z0-9._/-]+/g, '-').replace(/^-+|-+$/g, '')

export function ClassificationSelector({ selected, onSelect }: { selected: string[]; onSelect: (tag: string) => void }) {
  const client = useQueryClient()
  const catalog = useQuery({ queryKey: ['classification-options'], queryFn: () => request<{ categories: Category[] }>('/classification-options'), retry: false, staleTime: 30000 })
  const [category, setCategory] = useState('type')
  const [adding, setAdding] = useState<'tag' | 'category' | null>(null)
  const [name, setName] = useState('')
  const [prefix, setPrefix] = useState('')
  const options = catalog.data?.categories?.find(item => item.code === category)?.options ?? []
  const newTag = (category ? category + ':' : '') + slug(name)
  const created = (tag: string) => { onSelect(tag); setAdding(null); setName(''); void client.invalidateQueries({ queryKey: ['classification-options'] }) }
  const createTag = useMutation({ mutationFn: () => request<Option>('/classification-options', 'POST', { category, value: slug(name), label: name.trim() }), onSuccess: option => created(option.tag), onError: error => { if (error instanceof RequestError && error.status === 409) created(newTag) } })
  const createCategory = useMutation({ mutationFn: () => request<{ code: string }>('/classification-categories', 'POST', { code: prefix, label: name.trim() }), onSuccess: async value => { await client.invalidateQueries({ queryKey: ['classification-options'] }); setCategory(value.code); setAdding(null); setName('') } })
  const busy = createTag.isPending || createCategory.isPending
  if (!catalog.data?.categories?.length) return <small className="muted">{catalog.isPending ? 'Loading tag options…' : 'Type tags below while the shared catalog is unavailable.'}</small>
  return <div className="classification-selector">
    <div className="classification-dropdowns"><label>Category<select aria-label="Tag category" value={category === '' ? '__general__' : category} disabled={busy} onChange={event => { if (event.target.value === '__new__') { setAdding('category'); setName(''); setPrefix(''); createCategory.reset() } else { setCategory(event.target.value === '__general__' ? '' : event.target.value); setAdding(null) } }}>
      {catalog.data.categories.map(item => <option key={item.code} value={item.code === '' ? '__general__' : item.code}>{item.label}</option>)}<option value="__new__">+ Add a category…</option>
    </select></label><label>Value<select aria-label="Choose classification tag" value="" disabled={busy} onChange={event => { if (event.target.value) onSelect(event.target.value) }}><option value="">Choose a tag…</option>{options.map(option => <option value={option.tag} key={option.tag} disabled={selected.includes(option.tag)}>{option.label}{selected.includes(option.tag) ? ' · added' : ''}</option>)}</select></label><button type="button" className="text-button" disabled={busy} onClick={() => { setAdding('tag'); setName(''); createTag.reset() }}><Plus size={13} />New tag</button></div>
    {adding && <div className="new-classification"><label>{adding === 'category' ? 'New category name' : 'New tag name'}<input aria-label={adding === 'category' ? 'New category name' : 'New tag name'} value={name} maxLength={adding === 'category' ? 64 : 100} onChange={event => { setName(event.target.value); if (adding === 'category') setPrefix(slug(event.target.value).slice(0, 24)) }} placeholder={adding === 'category' ? 'e.g. Cost center or Project' : 'e.g. Information Technology'} disabled={busy} /></label>
      {adding === 'category' ? <details><summary>Customize tag prefix</summary><label>Tag prefix<input value={prefix} maxLength={24} onChange={event => setPrefix(event.target.value.toLowerCase())} /></label></details> : <small>Creates <code>{newTag}</code> in the shared catalog.</small>}
      {(adding === 'category' ? createCategory.isError : createTag.isError) && <p role="alert" className="field-error">{(adding === 'category' ? createCategory.error : createTag.error)?.message}</p>}
      <div className="row-actions"><button type="button" disabled={busy} onClick={() => setAdding(null)}>Cancel</button><button type="button" disabled={busy || !name.trim() || (adding === 'category' ? !prefix : !slug(name))} onClick={() => { if (adding === 'category') createCategory.mutate(); else { const existing = options.find(option => option.tag === newTag); if (existing) created(existing.tag); else createTag.mutate() } }}>{busy ? 'Creating…' : adding === 'category' ? 'Create category' : 'Create and add tag'}</button></div>
    </div>}
  </div>
}
