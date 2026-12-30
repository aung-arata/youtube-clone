import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import SubscribeButton from '../SubscribeButton'

let auth
vi.mock('../../contexts/AuthContext', () => ({ useAuth: () => auth }))

const mockNavigate = vi.fn()
vi.mock('react-router-dom', () => ({ useNavigate: () => mockNavigate }))

const signedIn = { user: { id: 1 }, token: 'my-token' }
const respond = (status, body) => ({ ok: status < 400, status, json: async () => body })

// Answers the first request with the current state and later ones with `status`.
const stubFetch = (subscribed, status) => {
  const fetchMock = vi.fn(async (url, options = {}) =>
    options.method ? respond(status) : respond(200, { subscribed }))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

beforeEach(() => {
  auth = signedIn
  mockNavigate.mockClear()
})
afterEach(() => vi.unstubAllGlobals())

describe('SubscribeButton', () => {
  it('subscribes the signed-in user', async () => {
    const fetchMock = stubFetch(false, 201)
    render(<SubscribeButton channelName="AC/DC" />)
    const button = screen.getByRole('button', { name: 'Subscribe' })
    await waitFor(() => expect(button).toBeEnabled())
    fireEvent.click(button)

    expect(await screen.findByRole('button', { name: 'Subscribed' })).toBeEnabled()
    const [url, options] = fetchMock.mock.calls[1]
    expect(url).toMatch(/\/api\/users\/1\/subscriptions$/)
    expect(options).toMatchObject({ method: 'POST', body: '{"channel_name":"AC/DC"}' })
    expect(options.headers.Authorization).toBe('Bearer my-token')
  })

  it('unsubscribes with the channel name escaped', async () => {
    const fetchMock = stubFetch(true, 204)
    render(<SubscribeButton channelName="AC/DC" />)
    const button = await screen.findByRole('button', { name: 'Subscribed' })
    await waitFor(() => expect(button).toBeEnabled())
    fireEvent.click(button)

    expect(await screen.findByRole('button', { name: 'Subscribe' })).toBeInTheDocument()
    const [url, options] = fetchMock.mock.calls[1]
    expect(url).toMatch(/\/subscriptions\/AC%2FDC$/)
    expect(options.method).toBe('DELETE')
  })

  it.each([
    ['stays unsubscribed when the server refuses', 500, 'Subscribe'],
    ['shows subscribed when another tab was faster', 409, 'Subscribed'],
  ])('%s', async (_, status, label) => {
    const fetchMock = stubFetch(false, status)
    render(<SubscribeButton channelName="c" />)
    const button = screen.getByRole('button')
    await waitFor(() => expect(button).toBeEnabled())
    fireEvent.click(button)
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(button).toBeEnabled())
    expect(button).toHaveTextContent(new RegExp(`^${label}$`))
  })

  it('sends signed-out visitors to the login page', () => {
    auth = { user: null, token: null }
    const fetchMock = stubFetch(false, 201)
    render(<SubscribeButton channelName="c" />)
    fireEvent.click(screen.getByRole('button', { name: 'Subscribe' }))
    expect(mockNavigate).toHaveBeenCalledWith('/login')
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
