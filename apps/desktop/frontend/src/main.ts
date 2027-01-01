import { createApp } from 'vue'
import App from './App.vue'
import QuickPanelView from './views/QuickPanelView.vue'

const isQuickPanel = window.location.hash.startsWith('#/quick-panel')
createApp(isQuickPanel ? QuickPanelView : App).mount('#app')
