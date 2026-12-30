// Uploaded files are stored as a path on the API, everything else as a full URL.
export function resolveMediaUrl(url) {
  if (!url) return null
  const apiUrl = import.meta.env.VITE_API_URL || 'http://localhost:8080'
  return url.startsWith('/uploads') ? `${apiUrl}/api${url}` : url
}
