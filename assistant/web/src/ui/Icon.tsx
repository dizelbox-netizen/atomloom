import type { PageId } from "../App";

const paths = {
  sections: "M3 3h7v7H3ZM14 3h7v7h-7ZM3 14h7v7H3ZM14 14h7v7h-7Z",
  down: "m6 9 6 6 6-6",
  up: "m6 15 6-6 6 6",
  go: "m9 6 6 6-6 6",
  close: "M6 6l12 12M6 18 18 6",
  sort: "M3 6h17M3 12h12M3 18h7",
  pin: "m15 3 6 6-4 1-4 5-1 5-8-8 5-1 5-4ZM4 20l4-4",
  check: "m4 12 5 5L20 6",
  duty: "M3 14v-3a9 9 0 0 1 18 0v5a4 4 0 0 1-4 4h-4M3 11h4v6H3ZM17 11h4v6h-4Z",
  home: "M3 10 12 3l9 7v10H15v-7H9v7H3Z",
  tasks: "M3 6l2 2 4-4M12 6h9M3 13l2 2 4-4M12 13h9M3 20h6m3 0h9",
  inbox: "M3 13 6 4h12l3 9v7H3ZM3 13h5l2 3h4l2-3h5",
  clone: "M3 7V5a1 1 0 0 1 1-1h6l3 3h7a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1Z M3 10h18",
  goals: "M20 12a8 8 0 1 1-8-8m4 8a4 4 0 1 1-4-4m0 4 8-8m-4 4V4l3-2v3h3l-2 3Z",
  skills: "M9 4H4v5a3 3 0 1 1 0 6v5h5a3 3 0 1 1 6 0h5v-5a3 3 0 1 0 0-6V4h-5a3 3 0 1 1-6 0Z",
  connectors: "M9 3v5m6-5v5M5 8h14m-2 0v4a5 5 0 0 1-10 0V8m5 9v2a2 2 0 0 1-2 2H5",
  knowledge: "M12 6C9 4 6 4 3 5v14q5-2 9 0 4-2 9 0V5q-5-1-9 1Zm0 0v13",
  agents: "M12 3v4m-2-4h4M4 9q0-2 2-2h12q2 0 2 2v9q0 2-2 2H6q-2 0-2-2ZM2 12v3m20-3v3M9 12v2m6-2v2",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 6 6",
  copy: "M9 9h11v12H9zM15 6V3H4v12h2",
  listen: "M3 9h4l5-4v14l-5-4H3zM16 9a4.4 4.4 0 0 1 0 6m3-9a8.5 8.5 0 0 1 0 12",
  play: "M6 4l13 8-13 8z",
  stop: "M5 5h14v14H5z",
  retry: "M3 4v6h6M3.5 10a9 9 0 1 1 .5 6",
  notice: "M21 12a9 9 0 1 0-18 0 9 9 0 0 0 18 0M12 8v5m0 3h.01",
  pause: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0ZM10 9v6m4-6v6",
  attention: "M18 9a6 6 0 1 0-12 0c0 5-2 6-3 8h18c-1-2-3-3-3-8Zm-8 11q2 2 4 0",
  commitments: "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0Zm-9-5v5l4 2",
  settings: "M3 6h5m4 0h9M3 12h11m4 0h3M3 18h3m4 0h11M8 4h4v4H8zm6 6h4v4h-4zm-8 6h4v4H6Z",
  diagnostics: "M2 12h5l3-8 4 16 3-8h5",
  digests: "M4 3h14v16a2 2 0 0 0 4 0V9h-4M4 3v16q0 2 2 2h14M8 8h6m-6 4h6m-6 4h3",
  radar: "M19 6a9 9 0 1 1-4-3m1 6a5 5 0 1 1-5-2m1 5 9-9",
  dayplan: "M3 5h18v16H3ZM3 10h18M7 3v4m10-4v4m-9 8 3 2 5-4",
  meetings: "M3 5h13v14H3Zm13 5 5-3v10l-5-3Z",
  optimization: "M3 18 10 11l4 3 7-9M14 5h7v7",
  docs: "M5 3h10l4 4v14H5Zm9 0v5h5M9 12h6m-6 4h6",
  learning: "M2 9 12 4l10 5-10 5ZM6 12v5q6 5 12 0v-5m4-3v7",
  contacts: "M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM4 21a8 6 0 0 1 16 0",
  compute: "M3 4h18v13H3Zm9 13v3m-4 0h8",
  external: "M13 4h7v7m0-7L10 14m0-9H4v15h15v-6",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  plus: "M5 12h14M12 5v14",
  back: "M20 12H4m7-7-7 7 7 7",
  collapse: "M3 4h18v16H3Zm6 0v16m7-11-3 3 3 3",
  expand: "M3 4h18v16H3Zm6 0v16m4-11 3 3-3 3",
  list: "M4 6h1m4 0h11M4 12h1m4 0h11M4 18h1m4 0h11",
  groups: "M3 4h18v5H3Zm0 10h8v6H3Zm12 0h6v6h-6Z",
  cards: "M4 4h6v6H4Zm10 0h6v6h-6ZM4 14h6v6H4Zm10 0h6v6h-6Z",
  compact: "M4 5h16M4 10h16M4 15h16M4 20h16",
  comfortable: "M4 5h16M4 12h16M4 19h16",
  note: "M3 4h18v13H9l-5 4v-4H3Z",
  send: "M12 20V4m-7 7 7-7 7 7",
  dark: "M20 15A9 9 0 0 1 9 4a9 9 0 1 0 11 11Z",
  light: "M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1",
} satisfies Record<PageId, string> & Record<string, string>;

export type IconName = keyof typeof paths;

export function Icon({ name, size = 18 }: { name: IconName; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor"
      strokeWidth={name === "more" ? 3.5 : 1.75} strokeLinecap="round" strokeLinejoin="round"
      className="shrink-0" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}
