export const backend = new Proxy({}, {
  get: (_, method) => (...args) => {
    const invoke = window.go?.main?.App?.[method]
    return invoke ? invoke(...args) : Promise.reject(new Error('请通过 Wails 桌面应用打开工作台'))
  },
})

export function subscribe(listener) {
  return window.runtime?.EventsOn('chat:stream', listener) ?? (() => {})
}

export function openReference(event) {
  event.preventDefault()
  const url = event.currentTarget.href
  if (url.startsWith('https://')) window.runtime?.BrowserOpenURL(url)
}
