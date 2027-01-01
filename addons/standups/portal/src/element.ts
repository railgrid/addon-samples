import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { StandupsContext } from './context'

export class StandupsElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<StandupsContext | null>(null)

  set railgridContext(value: StandupsContext | null) {
    this.context.value = value
  }
  get railgridContext(): StandupsContext | null {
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
