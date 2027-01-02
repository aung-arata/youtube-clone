import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { AuthProvider, useAuth } from '../AuthContext'

let auth
function Probe() {
  auth = useAuth()
  return <p data-testid="user">{JSON.stringify(auth.user)}</p>
}
const shownUser = () => JSON.parse(screen.getByTestId('user').textContent)

const users = {
  'ann@example.com': { id: 1, username: 'ann', avatar: '' },
  'bob@example.com': { id: 2, username: 'bob', avatar: '' },
}

beforeEach(() => {
  localStorage.clear()
  let current
  vi.stubGlobal('fetch', vi.fn(async (url, options) => {
    if (url.endsWith('/auth/login')) {
      current = users[JSON.parse(options.body).email]
      return { ok: true, json: async () => ({ token: 't', user: current }) }
    }
    return { ok: true, json: async () => current }
  }))
})

afterEach(() => vi.unstubAllGlobals())

async function signIn(email) {
  await act(() => auth.login(email, 'secret1'))
  await waitFor(() => expect(shownUser()).toEqual(users[email]))
}

describe('updateUser', () => {
  it('shows a change to the signed-in user', async () => {
    render(<AuthProvider><Probe /></AuthProvider>)
    await signIn('ann@example.com')
    act(() => auth.updateUser({ id: 1, avatar: '/a.jpg' }))
    expect(shownUser()).toEqual({ id: 1, username: 'ann', avatar: '/a.jpg' })
  })

  it('does not bring back a user who signed out while the change was saved', async () => {
    render(<AuthProvider><Probe /></AuthProvider>)
    await signIn('ann@example.com')
    const { updateUser } = auth // the page that started the upload still holds this one
    act(() => auth.logout())
    act(() => updateUser({ id: 1, avatar: '/a.jpg' }))
    expect(shownUser()).toBeNull()
  })

  it('does not give the change to another user who signed in', async () => {
    render(<AuthProvider><Probe /></AuthProvider>)
    await signIn('ann@example.com')
    const { updateUser } = auth
    act(() => auth.logout())
    await signIn('bob@example.com')
    act(() => updateUser({ id: 1, username: 'ann', avatar: '/a.jpg' }))
    expect(shownUser()).toEqual(users['bob@example.com'])
  })
})
