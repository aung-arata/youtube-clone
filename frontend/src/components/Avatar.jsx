import React from 'react'
import { resolveMediaUrl } from '../utils/media'

// The user's picture, or the first letter of their name when they have none.
// className sets the size.
function Avatar({ user, className }) {
  const src = resolveMediaUrl(user.avatar)
  if (src) {
    return <img src={src} alt={user.username} className={`rounded-full object-cover ${className}`} />
  }
  return (
    <div className={`bg-blue-500 rounded-full flex items-center justify-center text-white font-semibold ${className}`}>
      {user.username.charAt(0).toUpperCase()}
    </div>
  )
}

export default Avatar
