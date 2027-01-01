// Custom element mounting the Vue app into light DOM so Console Violet Circuit tokens apply directly.

import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { SurveysContext } from './context'

export class SurveysElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<SurveysContext | null>(null)

  set railgridContext(value: SurveysContext | null) {
    this.context.value = value
  }
  get railgridContext(): SurveysContext | null {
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
