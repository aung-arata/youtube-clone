import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import UserProfile from '../UserProfile'

vi.mock('../../contexts/AuthContext', () => ({
  useAuth: () => ({ user: { id: 1 }, token: 'my-token' }),
}))

afterEach(() => vi.unstubAllGlobals())

describe('UserProfile', () => {
  it('sends the token when saving the profile', async () => {
    const profile = { id: 1, username: 'ann', email: 'ann@example.com', avatar: '' }
    const fetchMock = vi.fn(async (url, options = {}) => ({
      ok: true,
      json: async () => (options.method === 'PUT' ? JSON.parse(options.body) : profile),
    }))
    vi.stubGlobal('fetch', fetchMock)

    render(<UserProfile userId={1} />)
    fireEvent.click(await screen.findByText('Edit Profile'))
    fireEvent.change(screen.getByDisplayValue('ann'), { target: { value: 'anna' } })
    fireEvent.click(screen.getByText('Save'))

    expect(await screen.findByText('anna')).toBeInTheDocument()
    await waitFor(() => {
      const [url, options] = fetchMock.mock.calls.find(([, o]) => o?.method === 'PUT')
      expect(url).toMatch(/\/api\/users\/1$/)
      expect(options.headers.Authorization).toBe('Bearer my-token')
    })
  })
})
