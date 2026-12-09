import { ref } from 'vue'

export type SiteLang = 'en' | 'zh'

const STORAGE_KEY = 'fractalmind.site.lang'
const currentLang = ref<SiteLang>('en')
let initialized = false

export function useSiteLang() {
  function initSiteLang() {
    if (initialized || typeof window === 'undefined') return
    initialized = true
    try {
      const saved = window.localStorage.getItem(STORAGE_KEY)
      if (saved === 'en' || saved === 'zh') {
        currentLang.value = saved
      }
    } catch {
      // Ignore storage access restrictions
    }
  }

  function setLang(lang: SiteLang) {
    currentLang.value = lang
    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(STORAGE_KEY, lang)
      } catch {
        // Ignore storage access restrictions
      }
    }
  }

  return {
    lang: currentLang,
    initSiteLang,
    setLang,
  }
}
