// Entry script loaded by the Railgrid console.

import { elementTag } from './addon'
import { SurveysElement } from './element'
import styles from './style.css?raw'

const tag = elementTag(document.currentScript)

if (!customElements.get(tag)) {
  const style = document.createElement('style')
  style.id = `${tag}-css`
  style.textContent = styles
  document.head.appendChild(style)
  customElements.define(tag, class extends SurveysElement {})
}
