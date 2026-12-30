import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Routes, Route } from 'react-router-dom'
import VideoPage from '../VideoPage'

let auth
vi.mock('../../contexts/AuthContext', () => ({ useAuth: () => auth }))

const video = {
  id: 5, title: 'Clip', url: '/uploads/videos/clip.mp4', channel_name: 'c', views: 1,
  likes: 10, dislikes: 3, processing_status: 'ready', uploaded_at: '2026-01-01T00:00:00Z',
}

// Answers the video page's own requests, and reactions with `result`.
const setup = async (myReaction, result) => {
  const fetchMock = vi.fn(async (url) => {
    if (/\/(like|dislike|reaction)$/.test(url)) return { ok: Boolean(result), json: async () => result }
    return { ok: true, json: async () => (url.endsWith('/videos/5') ? { ...video, my_reaction: myReaction } : []) }
  })
  vi.stubGlobal('fetch', fetchMock)
  const { container } = render(
    <MemoryRouter initialEntries={['/video/5']}>
      <Routes>
        <Route path="/video/:id" element={<VideoPage />} />
        <Route path="/login" element={<p>Login page</p>} />
      </Routes>
    </MemoryRouter>
  )
  await screen.findByRole('button', { name: 'Like' })
  const reactions = () => fetchMock.mock.calls
    .filter(([url]) => /\/(like|dislike|reaction)$/.test(url))
    .map(([url, { method, headers }]) => [method, url.replace(/^.*\/api/, ''), headers.Authorization])
  return { reactions, player: () => container.querySelector('video') }
}

const like = () => screen.getByRole('button', { name: 'Like' })
const dislike = () => screen.getByRole('button', { name: 'Dislike' })

beforeEach(() => {
  auth = { user: { id: 1, username: 'ann' }, token: 'my-token' }
  sessionStorage.setItem('view_counted_5', '1')
})
afterEach(() => vi.unstubAllGlobals())

describe('VideoPage reactions', () => {
  it('likes a video without restarting the player', async () => {
    const { reactions, player } = await setup(undefined, { likes: 11, dislikes: 3, my_reaction: 'like' })
    const before = player()
    fireEvent.click(like())
    await waitFor(() => expect(like()).toHaveAttribute('aria-pressed', 'true'))
    expect(like()).toHaveTextContent('11')
    expect(player()).toBe(before)
    expect(reactions()).toEqual([['POST', '/videos/5/like', 'Bearer my-token']])
  })

  it('switches from like to dislike', async () => {
    const { reactions } = await setup('like', { likes: 9, dislikes: 4, my_reaction: 'dislike' })
    expect(like()).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(dislike())
    await waitFor(() => expect(dislike()).toHaveAttribute('aria-pressed', 'true'))
    expect(like()).toHaveAttribute('aria-pressed', 'false')
    expect(reactions()).toEqual([['POST', '/videos/5/dislike', 'Bearer my-token']])
  })

  it('takes the like back on a second click', async () => {
    const { reactions } = await setup('like', { likes: 9, dislikes: 3, my_reaction: '' })
    fireEvent.click(like())
    await waitFor(() => expect(like()).toHaveAttribute('aria-pressed', 'false'))
    expect(reactions()).toEqual([['DELETE', '/videos/5/reaction', 'Bearer my-token']])
  })

  it('changes nothing when the server refuses', async () => {
    const { reactions } = await setup(undefined, null)
    fireEvent.click(like())
    await waitFor(() => expect(reactions()).toHaveLength(1))
    await waitFor(() => expect(like()).toBeEnabled())
    expect(like()).toHaveAttribute('aria-pressed', 'false')
    expect(like()).toHaveTextContent('10')
  })

  it('sends signed-out visitors to the login page', async () => {
    auth = { user: null, token: null }
    const { reactions } = await setup(undefined, null)
    fireEvent.click(like())
    expect(await screen.findByText('Login page')).toBeInTheDocument()
    expect(reactions()).toEqual([])
  })
})
