export class RequestError extends Error {
  requestId: string | null

  constructor(response: Response) {
    super('Request failed')
    this.requestId = response.headers.get('X-Request-ID') || null
  }
}

export async function parseResponse<T>(response: Response, parse: (body: unknown) => T): Promise<T> {
  if (!response.ok) throw new RequestError(response)
  return response.json().then(parse).catch(() => { throw new RequestError(response) })
}
