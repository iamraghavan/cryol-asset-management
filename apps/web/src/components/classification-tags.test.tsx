import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { TagInput } from './classification-tags'

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

function Form() {
  const [tags, setTags] = useState<string[]>([])
  return <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><form><TagInput value={tags} onChange={setTags} /><output aria-label="Saved tag values">{tags.join(',')}</output><button>Save</button></form></QueryClientProvider>
}

it('adds normalized unique chips with Enter and lets users remove them', () => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ items: [] })))
  render(<Form />)
  const input = screen.getByRole('textbox', { name: 'Classification tags' })
  fireEvent.change(input, { target: { value: 'CRITICAL, department:finance, critical' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(screen.getByLabelText('Saved tag values').textContent).toBe('critical,department:finance')
  expect((input as HTMLInputElement).value).toBe('')
  fireEvent.click(screen.getByRole('button', { name: 'Remove tag critical' }))
  expect(screen.getByLabelText('Saved tag values').textContent).toBe('department:finance')
})

it('blocks form validity for an invalid draft instead of silently discarding it', () => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ items: [] })))
  render(<Form />)
  const input = screen.getByRole<HTMLInputElement>('textbox', { name: 'Classification tags' })
  fireEvent.change(input, { target: { value: 'invalid!' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(input.checkValidity()).toBe(false)
  expect(screen.getByLabelText('Saved tag values').textContent).toBe('')
  fireEvent.change(input, { target: { value: 'type:keyboard' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(input.checkValidity()).toBe(true)
  expect(screen.getByLabelText('Saved tag values').textContent).toBe('type:keyboard')
})
