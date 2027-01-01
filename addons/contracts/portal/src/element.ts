import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { ContractsContext } from './context'

export class ContractsElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<ContractsContext | null>(null)

  set railgridContext(value: ContractsContext | null) {
    this.context.value = value
  }
  get railgridContext(): ContractsContext | null {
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
