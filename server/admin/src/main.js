import { createApp } from 'vue'
import { createVuetify } from 'vuetify'
import { zhHans } from 'vuetify/locale'
import { aliases, mdi } from 'vuetify/iconsets/mdi-svg'
import 'vuetify/styles'
import './style.css'
import App from './App.vue'

const fields = { variant: 'outlined', density: 'compact', color: 'primary', hideDetails: 'auto' }
const vuetify = createVuetify({
  locale: { locale: 'zhHans', messages: { zhHans } },
  icons: { defaultSet: 'mdi', aliases, sets: { mdi } },
  theme: {
    defaultTheme: localStorage.getItem('ht-color') === 'dark' ? 'dark' : 'light',
    themes: {
      light: {
        dark: false,
        colors: { primary: '#5743dc', background: '#f6f7fb', surface: '#ffffff', error: '#cf354c' },
      },
      dark: {
        dark: true,
        colors: { primary: '#a69afa', background: '#11131e', surface: '#1b1e2c', error: '#ff889a' },
      },
    },
  },
  defaults: {
    VBtn: { elevation: 0, rounded: 'lg', height: 34 },
    VTextField: fields,
    VSelect: fields,
    VCombobox: { ...fields, hideSelected: true, menuProps: { location: 'top start' } },
    VTextarea: fields,
    VDialog: { maxWidth: 550 },
    VCard: { rounded: 'xl', elevation: 0 },
  },
})
createApp(App).use(vuetify).mount('#app')
