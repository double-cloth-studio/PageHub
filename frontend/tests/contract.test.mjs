import test from 'node:test'
import assert from 'node:assert/strict'
import { readFile, readdir } from 'node:fs/promises'
import { loadModule } from './load-module.mjs'

const { loadCatalog } = await loadModule("../src/api/client.ts")

test('公开清单失败时读取快照，旧状态必须重置为未知', async (t) => {
  const app = { id: "demo", name: "演示", path: "/demo/", state: "healthy" }
  const calls = []
  const fetch = t.mock.method(globalThis, "fetch", async (path, init) => {
    calls.push(path)
    assert.deepEqual(init.headers, {})
    return path.endsWith("catalog.json") ? Response.json([app]) : new Response(null, {status: 503})
  })
  const signal = new AbortController().signal
  assert.deepEqual(await loadCatalog("", signal), { entries: [{ ...app, state: "unknown" }], snapshot: true })
  assert.deepEqual(calls, ["/_pagehub/api/apps", "/_pagehub/catalog.json"])
  fetch.mock.mockImplementation(async () => Response.json([app]))
  assert.equal((await loadCatalog("", signal)).snapshot, false)
})

test('管理清单与已取消的公开请求不会回退到静态文件', async (t) => {
  const controller = new AbortController()
  const fetch = t.mock.method(globalThis, "fetch", async (path) => {
    if (path === "/_pagehub/api/apps") controller.abort()
    return Response.json({error: "请重新登录"}, {status: 401})
  })
  await assert.rejects(loadCatalog("session:test", controller.signal), {status: 401})
  await assert.rejects(loadCatalog("", controller.signal), {name: "AbortError"})
  assert.equal(fetch.mock.callCount(), 2)
})

test('门户源码不将管理凭据写入浏览器存储', async () => {
  const root = new URL('../src/', import.meta.url)
  for (const path of await readdir(root, { recursive: true })) {
    if (!/\.(vue|ts)$/.test(path)) continue
    const source = await readFile(new URL(path.replaceAll("\\", "/"), root), 'utf8')
    assert.doesNotMatch(source, /localStorage|sessionStorage|indexedDB/, path)
  }
})
