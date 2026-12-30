import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import PlaylistsPage from '../PlaylistsPage'

const auth = { user: { id: 1 }, token: 'my-token' }
vi.mock('../../contexts/AuthContext', () => ({ useAuth: () => auth }))

afterEach(() => vi.unstubAllGlobals())

const setup = async (created) => {
  vi.stubGlobal('fetch', vi.fn(async (url, options = {}) =>
    options.method === 'POST'
      ? { ok: created, json: async () => ({ id: 7, name: JSON.parse(options.body).name }) }
      : { ok: true, json: async () => null }))
  render(<MemoryRouter><PlaylistsPage /></MemoryRouter>)
  fireEvent.click(await screen.findByRole('button', { name: 'New playlist' }))
  fireEvent.change(screen.getByLabelText('Playlist name'), { target: { value: 'Music' } })
  fireEvent.click(screen.getByRole('button', { name: 'Create' }))
}

describe('PlaylistsPage', () => {
  it('shows a new playlist right after creating it', async () => {
    await setup(true)
    expect((await screen.findByText('Music')).closest('a')).toHaveAttribute('href', '/playlists/7')
    expect(screen.queryByLabelText('Playlist name')).not.toBeInTheDocument()
  })

  it('keeps the form open with an error when creating fails', async () => {
    await setup(false)
    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to create playlist')
    expect(screen.getByLabelText('Playlist name')).toHaveValue('Music')
  })
})
