import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import NotificationsPage from '../NotificationsPage'

const auth = { user: { id: 1 }, token: 'my-token' }
vi.mock('../../contexts/AuthContext', () => ({ useAuth: () => auth }))

afterEach(() => vi.unstubAllGlobals())

const setup = async (markReadOk) => {
  const fetchMock = vi.fn(async (url, options = {}) => ({
    ok: options.method === 'POST' ? markReadOk : true,
    json: async () => [{ id: 1, message: 'New video', is_read: false }],
  }))
  vi.stubGlobal('fetch', fetchMock)
  render(<MemoryRouter><NotificationsPage /></MemoryRouter>)
  const item = await screen.findByText('New video')
  expect(item).toHaveClass('font-semibold')
  fireEvent.click(screen.getByRole('button', { name: /read/i }))
  await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  return fetchMock
}

describe('NotificationsPage', () => {
  it('marks everything as read on the server', async () => {
    const fetchMock = await setup(true)
    expect(fetchMock.mock.calls[1][0]).toMatch(/\/api\/users\/1\/notifications\/mark-all-read$/)
    await waitFor(() => expect(screen.getByText('New video')).not.toHaveClass('font-semibold'))
  })

  it('keeps notifications unread when the server refuses', async () => {
    await setup(false)
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(screen.getByText('New video')).toHaveClass('font-semibold')
  })
})
