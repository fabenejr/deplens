// Inside the VS Code editor (deplens ui -embed, ADR-0026) the UI runs in a
// frame that cannot open windows. Links meant for a new tab are handed to the
// editor, which opens them in the browser.

export const EMBED_MESSAGE = 'deplens.openExternal'

export function initEmbed(): void {
  if (window.parent === window) return
  document.addEventListener(
    'click',
    (event) => {
      if (!(event.target instanceof Element)) return
      const link = event.target.closest('a')
      if (!link || link.target !== '_blank') return
      const url = new URL(link.href, window.location.href)
      if (url.protocol !== 'https:' && url.protocol !== 'http:') return
      event.preventDefault()
      // Only the editor may frame the UI (frame-ancestors), so the parent is
      // the editor. The message carries a public link, never the token.
      window.parent.postMessage({ type: EMBED_MESSAGE, url: url.href }, '*')
    },
    true,
  )
}
