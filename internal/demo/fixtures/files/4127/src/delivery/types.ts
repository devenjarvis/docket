export interface WebhookEvent {
  id: string;
  endpointId: string;
  payload: unknown;
}

export interface Endpoint {
  id: string;
  url: string;
  secret: string;
}
