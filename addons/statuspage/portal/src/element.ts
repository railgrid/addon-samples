// Custom element mounting the statuspage Vue app in the Console's light DOM.
import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { StatuspageContext } from './context'

export class StatuspageElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<StatuspageContext | null>(null)

  set railgridContext(value: StatuspageContext | null) {
    this.context.value = value
  }
  get railgridContext(): StatuspageContext | null {
    return this.context.value
  }

  connectedCallback(): void {
    if (this.app) return
    this.app = createApp({ render: () => h(App, { ctx: this.context.value }) })
    this.app.mount(this)
  }

  disconnectedCallback(): void {
    this.app?.unmount()
    this.app = null
  }
}
