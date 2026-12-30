import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '../contexts/AuthContext'
import CreatePlaylistForm from './CreatePlaylistForm'

function SaveToPlaylist({ videoId }) {
  const { user, token } = useAuth()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [creating, setCreating] = useState(false)
  const [playlists, setPlaylists] = useState(null)
  const [savedIn, setSavedIn] = useState(new Set())
  const [busyId, setBusyId] = useState(null)
  const [error, setError] = useState('')

  const apiUrl = import.meta.env.VITE_API_URL || 'http://localhost:8080'
  const headers = { Authorization: `Bearer ${token}` }

  const load = async () => {
    setError('')
    setPlaylists(null)
    try {
      const responses = await Promise.all([
        fetch(`${apiUrl}/api/users/${user.id}/playlists`, { headers }),
        fetch(`${apiUrl}/api/videos/${videoId}/playlists`, { headers }),
      ])
      if (responses.some((response) => !response.ok)) throw new Error('Failed to load playlists')
      const [all, containing] = await Promise.all(responses.map((response) => response.json()))
      setSavedIn(new Set(containing.playlist_ids))
      setPlaylists(all || [])
    } catch (err) {
      setError(err.message)
    }
  }

  const handleOpen = () => {
    if (!user) {
      navigate('/login')
      return
    }
    if (!open) load()
    setCreating(false)
    setOpen(!open)
  }

  const setSaved = async (playlistId, save) => {
    setError('')
    setBusyId(playlistId)
    try {
      const url = `${apiUrl}/api/playlists/${playlistId}/videos`
      const response = save
        ? await fetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', ...headers },
            body: JSON.stringify({ video_id: videoId }),
          })
        : await fetch(`${url}/${videoId}`, { method: 'DELETE', headers })
      // 409 and 404 mean that another tab already did the same.
      if (!response.ok && response.status !== (save ? 409 : 404)) {
        throw new Error('Failed to update playlist')
      }
      setSavedIn((prev) => {
        const next = new Set(prev)
        if (save) next.add(playlistId)
        else next.delete(playlistId)
        return next
      })
    } catch (err) {
      setError(err.message)
    } finally {
      setBusyId(null)
    }
  }

  const handleCreated = async (playlist) => {
    setPlaylists((prev) => [playlist, ...prev])
    setCreating(false)
    await setSaved(playlist.id, true)
  }

  return (
    <div className="relative">
      <button
        onClick={handleOpen}
        aria-expanded={open}
        className="flex items-center gap-1 px-4 py-2 bg-gray-100 dark:bg-gray-700 dark:text-gray-200 rounded-full hover:bg-gray-200 dark:hover:bg-gray-600"
      >
        <svg className="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
          <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 6h16M4 11h10M4 16h7m7-3v6m-3-3h6" />
        </svg>
        Save
      </button>
      {open && (
        <div className="absolute right-0 top-12 z-10 w-64 p-3 bg-white dark:bg-gray-800 border border-gray-200 dark:border-gray-700 rounded-lg shadow-lg">
          <p className="mb-2 text-sm font-semibold dark:text-white">Save to playlist</p>
          {error && <p role="alert" className="mb-2 text-sm text-red-600 dark:text-red-400">{error}</p>}
          {!playlists && !error && (
            <p className="text-sm text-gray-500 dark:text-gray-400">Loading playlists...</p>
          )}
          {playlists && (
            <>
              <div className="max-h-48 overflow-y-auto mb-2">
                {playlists.map((playlist) => (
                  <label key={playlist.id} className="flex items-center gap-2 py-1 text-sm dark:text-gray-200">
                    <input
                      type="checkbox"
                      checked={savedIn.has(playlist.id)}
                      disabled={busyId === playlist.id}
                      onChange={(e) => setSaved(playlist.id, e.target.checked)}
                    />
                    <span className="truncate">{playlist.name}</span>
                  </label>
                ))}
              </div>
              {creating ? (
                <CreatePlaylistForm onCreated={handleCreated} onCancel={() => setCreating(false)} />
              ) : (
                <button
                  onClick={() => setCreating(true)}
                  className="text-sm text-blue-600 dark:text-blue-400 hover:underline"
                >
                  New playlist
                </button>
              )}
            </>
          )}
        </div>
      )}
    </div>
  )
}

export default SaveToPlaylist
