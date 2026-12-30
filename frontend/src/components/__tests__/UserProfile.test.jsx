import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import UserProfile from '../UserProfile'

const updateUser = vi.fn()
vi.mock('../../contexts/AuthContext', () => ({
  useAuth: () => ({ user: { id: 1 }, token: 'my-token', updateUser }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  updateUser.mockClear()
})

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

  describe('avatar upload', () => {
    const profile = { id: 1, username: 'ann', email: 'ann@example.com', avatar: '' }

    const setup = async (uploadResponse, file) => {
      const fetchMock = vi.fn(async (url, options = {}) =>
        options.method === 'POST' ? uploadResponse : { ok: true, json: async () => profile })
      vi.stubGlobal('fetch', fetchMock)
      render(<UserProfile userId={1} />)
      expect(await screen.findByText('A')).toBeInTheDocument()
      fireEvent.change(screen.getByLabelText('Change picture'), { target: { files: [file] } })
      return fetchMock.mock.calls
    }

    it('uploads the picture and shows it', async () => {
      const saved = { ...profile, avatar: '/uploads/avatars/1.jpg?v=5' }
      const file = new File(['data'], 'me.png', { type: 'image/png' })
      const calls = await setup({ ok: true, json: async () => saved }, file)

      expect((await screen.findByAltText('ann')).src).toMatch(/\/api\/uploads\/avatars\/1\.jpg\?v=5$/)
      expect(updateUser).toHaveBeenCalledWith(saved)
      const [url, options] = calls[1]
      expect(url).toMatch(/\/api\/users\/1\/avatar$/)
      expect(options.headers).toEqual({ Authorization: 'Bearer my-token' })
      expect(options.body.get('avatar').name).toBe('me.png')

      // Saving the profile afterwards must not bring the old avatar back.
      fireEvent.click(screen.getByText('Edit Profile'))
      expect(screen.getByDisplayValue(saved.avatar)).toBeInTheDocument()
    })

    it('shows why the server refused the picture', async () => {
      const file = new File(['data'], 'me.png', { type: 'image/png' })
      await setup({ ok: false, text: async () => 'the file is not a JPEG or PNG picture' }, file)
      expect(await screen.findByRole('alert')).toHaveTextContent('not a JPEG or PNG')
      expect(updateUser).not.toHaveBeenCalled()
    })

    it('does not send a file over the limit', async () => {
      const file = new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'me.png', { type: 'image/png' })
      const calls = await setup(null, file)
      expect(await screen.findByRole('alert')).toHaveTextContent('5 MB or smaller')
      expect(calls).toHaveLength(1)
    })
  })
})
