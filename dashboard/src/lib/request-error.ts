export class RequestError extends Error {
  requestId: string | null

  constructor(response: Response) {
    super('Request failed')
    this.requestId = response.headers.get('X-Request-ID') || null
  }
}
