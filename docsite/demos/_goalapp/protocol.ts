// What the service worker (sw.ts) and a demo page (goalapp.ts) send each other: one request for an
// app, and its reply, over a MessageChannel. Each demo page runs its own copy of the app, under
// app/<id>/, and answers only the requests with its id.
export interface AppRequest {
  kind: "goalapp-fetch";
  app: string;
  url: string;
  method: string;
  headers: [string, string][];
  body: ArrayBuffer | null;
}

export interface AppReply {
  status: number;
  statusText: string;
  headers: [string, string][];
  body: ArrayBuffer | null;
}
