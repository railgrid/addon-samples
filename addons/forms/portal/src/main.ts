// Micro-frontend entry point loaded as a single <script> by the Console.
import { elementTag } from './addon'
import { FormsElement } from './element'
import styles from './style.css?raw'

const tag = elementTag(document.currentScript)

if (!customElements.get(tag)) {
  const style = document.createElement('style')
  style.id = `${tag}-css`
  style.textContent = styles
  document.head.appendChild(style)
  customElements.define(tag, class extends FormsElement {})
}
