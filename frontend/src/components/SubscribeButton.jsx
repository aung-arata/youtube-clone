import React, { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '../contexts/AuthContext'

function SubscribeButton({ channelName }) {
  const { user, token } = useAuth()
  const navigate = useNavigate()
  const [subscribed, setSubscribed] = useState(false)
  // Signed-in visitors can't click until we know whether they are subscribed.
  const [busy, setBusy] = useState(true)

  const userId = user?.id
  const listUrl = `${import.meta.env.VITE_API_URL || 'http://localhost:8080'}/api/users/${userId}/subscriptions`
  const channelUrl = `${listUrl}/${encodeURIComponent(channelName)}`

  useEffect(() => {
    setSubscribed(false)
    if (!userId) return
    let current = true
    setBusy(true)
    fetch(channelUrl, { headers: { Authorization: `Bearer ${token}` } })
      .then((response) => (response.ok ? response.json() : { subscribed: false }))
      .then((data) => { if (current) setSubscribed(data.subscribed) })
      .catch(() => {})
      .finally(() => { if (current) setBusy(false) })
    return () => { current = false }
  }, [userId, token, channelUrl])

  const handleClick = async () => {
    if (!user) {
      navigate('/login')
      return
    }
    setBusy(true)
    try {
      const response = subscribed
        ? await fetch(channelUrl, { method: 'DELETE', headers: { Authorization: `Bearer ${token}` } })
        : await fetch(listUrl, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
            body: JSON.stringify({ channel_name: channelName }),
          })
      // 409 and 404 mean that another tab already did the same.
      if (response.ok || response.status === (subscribed ? 404 : 409)) setSubscribed(!subscribed)
    } catch {
      // Silently fail
    } finally {
      setBusy(false)
    }
  }

  return (
    <button
      onClick={handleClick}
      disabled={Boolean(user) && busy}
      className={`px-4 py-2 rounded-full text-sm font-medium disabled:opacity-50 ${
        subscribed
          ? 'bg-gray-100 dark:bg-gray-700 dark:text-gray-200 hover:bg-gray-200 dark:hover:bg-gray-600'
          : 'bg-gray-900 dark:bg-gray-100 text-white dark:text-gray-900 hover:bg-gray-700 dark:hover:bg-gray-300'
      }`}
    >
      {subscribed ? 'Subscribed' : 'Subscribe'}
    </button>
  )
}

export default SubscribeButton
