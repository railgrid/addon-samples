import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { WikiContext } from './context'

export class WikiElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<WikiContext | null>(null)

  set railgridContext(value: WikiContext | null) {
    this.context.value = value
  }
  get railgridContext(): WikiContext | null {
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
