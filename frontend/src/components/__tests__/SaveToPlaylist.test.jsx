import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import SaveToPlaylist from '../SaveToPlaylist'

let auth
vi.mock('../../contexts/AuthContext', () => ({ useAuth: () => auth }))

const mockNavigate = vi.fn()
vi.mock('react-router-dom', () => ({ useNavigate: () => mockNavigate }))

const respond = (status, body) => ({ ok: status < 400, status, json: async () => body })

// A small stand-in for the server: video 5 is in "Music", not in "Later".
const stubFetch = (addStatus = 201) => {
  const fetchMock = vi.fn(async (url, { method = 'GET' } = {}) => {
    if (method === 'DELETE') return respond(204)
    if (method === 'POST') {
      return url.endsWith('/videos') ? respond(addStatus) : respond(201, { id: 3, name: 'New one' })
    }
    return url.includes('/users/')
      ? respond(200, [{ id: 1, name: 'Music' }, { id: 2, name: 'Later' }])
      : respond(200, { playlist_ids: [1] })
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const writes = (fetchMock) =>
  fetchMock.mock.calls
    .filter(([, options]) => options?.method)
    .map(([url, { method, body }]) => [method, url.replace(/^.*\/api/, ''), body && JSON.parse(body)])

beforeEach(() => {
  auth = { user: { id: 1 }, token: 'my-token' }
  mockNavigate.mockClear()
})
afterEach(() => vi.unstubAllGlobals())

const open = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }))

describe('SaveToPlaylist', () => {
  it('shows which playlists contain the video, and adds and removes it', async () => {
    const fetchMock = stubFetch()
    render(<SaveToPlaylist videoId={5} />)
    open()
    expect(await screen.findByLabelText('Music')).toBeChecked()
    expect(screen.getByLabelText('Later')).not.toBeChecked()

    fireEvent.click(screen.getByLabelText('Later'))
    await waitFor(() => expect(screen.getByLabelText('Later')).toBeChecked())
    fireEvent.click(screen.getByLabelText('Music'))
    await waitFor(() => expect(screen.getByLabelText('Music')).not.toBeChecked())

    expect(writes(fetchMock)).toEqual([
      ['POST', '/playlists/2/videos', { video_id: 5 }],
      ['DELETE', '/playlists/1/videos/5', undefined],
    ])
    expect(fetchMock.mock.calls.every(([, o]) => o.headers.Authorization === 'Bearer my-token')).toBe(true)
  })

  it('creates a playlist and puts the video in it', async () => {
    const fetchMock = stubFetch()
    render(<SaveToPlaylist videoId={5} />)
    open()
    fireEvent.click(await screen.findByRole('button', { name: 'New playlist' }))
    expect(screen.getByRole('button', { name: 'Create' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Playlist name'), { target: { value: ' New one ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(screen.getByLabelText('New one')).toBeChecked())
    expect(writes(fetchMock)).toEqual([
      ['POST', '/users/1/playlists', { name: 'New one' }],
      ['POST', '/playlists/3/videos', { video_id: 5 }],
    ])
  })

  it('leaves the box unticked and says so when adding fails', async () => {
    stubFetch(500)
    render(<SaveToPlaylist videoId={5} />)
    open()
    fireEvent.click(await screen.findByLabelText('Later'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to update playlist')
    expect(screen.getByLabelText('Later')).not.toBeChecked()
  })

  it('sends signed-out visitors to the login page', () => {
    auth = { user: null, token: null }
    const fetchMock = stubFetch()
    render(<SaveToPlaylist videoId={5} />)
    open()
    expect(mockNavigate).toHaveBeenCalledWith('/login')
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
