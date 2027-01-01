import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { K8sAccessContext } from './context'

export class K8sAccessElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<K8sAccessContext | null>(null)

  set railgridContext(value: K8sAccessContext | null) {
    this.context.value = value
  }
  get railgridContext(): K8sAccessContext | null {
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
