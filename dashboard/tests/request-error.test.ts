import assert from 'node:assert/strict'
import test from 'node:test'
import { parseResponse, RequestError } from '../src/lib/request-error.ts'

const headers = { 'X-Request-ID': 'req-1' }
const parseName = (body: unknown) => {
  const { name } = body as { name?: unknown }
  if (typeof name !== 'string') throw new Error('Invalid name')
  return name
}

test('parses a successful response', async () => {
  assert.equal(await parseResponse(Response.json({ name: 'Keysy' }), parseName), 'Keysy')
})

for (const [name, response] of [
  ['a failed status', Response.json({ name: 'Keysy' }, { status: 500, headers })],
  ['invalid JSON', new Response('<html>', { headers })],
  ['an unexpected body', Response.json({}, { headers })],
] as const) {
  test(`keeps the request ID for ${name}`, async () => {
    await assert.rejects(parseResponse(response, parseName), (error) => error instanceof RequestError && error.requestId === 'req-1')
  })
}
