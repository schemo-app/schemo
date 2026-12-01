import '@wailsio/runtime'

import App from './App.vue'
import './style.css'
import { mountWindow } from './boot'
import { splashPainted } from './lib/splash'

void splashPainted().then(() => mountWindow(App))
