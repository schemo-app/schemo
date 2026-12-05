// Runs before the first paint of every window, ahead of any IPC: the theme, the language and the
// glass flag Go put on the window's address (internal/desktop/appearance.go). A classic, blocking
// script on purpose, kept out of the HTML so the pages carry no inline script.
(() => {
    const root = document.documentElement

    try {
        const params = new URLSearchParams(location.search)
        const theme = params.get('theme') || localStorage.getItem('schemo-theme')
        const language = params.get('lang') || localStorage.getItem('schemo-lang')

        root.classList.add(
            theme === 'dark' || theme === 'light'
                ? theme
                : matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
        )
        root.lang = language && language !== 'system' ? language : navigator.language || 'en'

        if (params.get('translucent') === '1') {
            root.classList.add('window-translucent')
        }
    } catch {
        root.classList.add('light')
        root.lang = 'en'
    }
})()
