import { ref } from 'vue'
import { api, activeID, site, catalog, sitePath } from './api'
import { type Order, type Line, randomID } from './model'
export type Job = {
  action: string
  name?: string
  category?: string
  revision?: string
  args?: string[]
  data?: unknown
}
export function controls() {
  const id = activeID.value,
    rev = site.value?.revision,
    world = site.value?.world
  const order = ref<Order>()
  const current = () => id === activeID.value && rev === site.value?.revision && world === site.value?.world
  async function read<T>(job: Job, ref?: string, proof?: unknown) {
    if (!current()) throw new Error('站点已变化')
    const result = await api<T>(sitePath(id) + '/manage', { world, revision: rev, job, ref, proof })
    if (!current()) throw new Error('当前世界已变化，请刷新')
    return result
  }
  async function preview(line: Line, refs: string[] = [], secret?: { job?: Job; address?: string }) {
    if (!current() || !world || !catalog.value) throw new Error('请先核对站点和世界')
    const result = await api<Order>('app/grants/preview', {
      site: id,
      world,
      catalog: catalog.value.version,
      business: randomID(),
      refs,
      lines: [line],
      private: secret,
    })
    if (!current() || result.site !== id || result.world !== world) throw new Error('预览已失效，请刷新')
    order.value = result
  }
  return { order, read, preview }
}
