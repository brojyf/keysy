const theme = document.cookie.split('; ').find((cookie) => cookie.startsWith('keysy-theme='))?.slice(12)
const dark = theme === 'dark' || (theme !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
document.documentElement.classList.toggle('dark', dark)
