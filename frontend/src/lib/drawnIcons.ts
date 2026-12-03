// The design's own glyphs. It draws its icons itself, on the library's 24-unit grid but with lines of
// its own (the save icon, the folder, the lock, the copy), so a name listed here is drawn from these
// parts instead of the library's; names the design never draws keep the library's.

type Part = ['path' | 'circle' | 'rect', Record<string, string>]

export interface Glyph {
  parts: Part[]
  /** Drawn filled rather than stroked: the dots, the pause and the play marks. */
  fill?: boolean
}

export const DRAWN: Record<string, Glyph | undefined> = {
  Check: { parts: [['path', {d: 'm5 13 4 4L19 7'}]] },
  ChevronRight: { parts: [['path', {d: 'm9 6 6 6-6 6'}]] },
  ChevronLeft: { parts: [['path', {d: 'm15 6-6 6 6 6'}]] },
  Search: { parts: [['circle', {cx: '11', cy: '11', r: '7'}], ['path', {d: 'm20 20-4.4-4.4'}]] },
  Plus: { parts: [['path', {d: 'M12 5v14M5 12h14'}]] },
  X: { parts: [['path', {d: 'M6 6l12 12M18 6 6 18'}]] },
  Folder: { parts: [['path', {d: 'M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z'}]] },
  FolderPlus: { parts: [['path', {d: 'M3 7a2 2 0 0 1 2-2h4.5l2 2H19a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z'}], ['path', {d: 'M12 10.5v6M9 13.5h6'}]] },
  FolderInput: { parts: [['path', {d: 'M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z'}], ['path', {d: 'M12 11v5M9.5 13.5 12 16l2.5-2.5'}]] },
  Save: { parts: [['path', {d: 'M5.5 3.5h9.9a1.5 1.5 0 0 1 1.06.44l3.6 3.6a1.5 1.5 0 0 1 .44 1.06v9.9a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2z'}], ['path', {d: 'M8.5 16h7'}]] },
  Lock: { parts: [['rect', {x: '4.5', y: '10.5', width: '15', height: '10', rx: '2.5'}], ['path', {d: 'M8 10.5V7.5a4 4 0 0 1 8 0v3'}]] },
  ArrowUpRight: { parts: [['path', {d: 'M7 17 17 7M9 7h8v8'}]] },
  ArrowUp: { parts: [['path', {d: 'M12 19V6M6 11.5 12 5.5l6 6'}]] },
  Download: { parts: [['path', {d: 'M12 4v11M7.5 10.5 12 15l4.5-4.5M5 19.5h14'}]] },
  Upload: { parts: [['path', {d: 'M12 15V4M7.5 8.5 12 4l4.5 4.5M5 19.5h14'}]] },
  Radio: { parts: [['circle', {cx: '12', cy: '12', r: '2'}], ['path', {d: 'M8.5 15.5a5 5 0 0 1 0-7M15.5 8.5a5 5 0 0 1 0 7M5.6 18.4a9 9 0 0 1 0-12.8M18.4 5.6a9 9 0 0 1 0 12.8'}]] },
  Globe: { parts: [['circle', {cx: '12', cy: '12', r: '8.5'}], ['path', {d: 'M3.5 12h17M12 3.5c2.4 2.4 3.5 5.2 3.5 8.5s-1.1 6.1-3.5 8.5c-2.4-2.4-3.5-5.2-3.5-8.5s1.1-6.1 3.5-8.5'}]] },
  Clock: { parts: [['circle', {cx: '12', cy: '12', r: '8.5'}], ['path', {d: 'M12 7.5V12l3 2'}]] },
  History: { parts: [['path', {d: 'M3.5 12a8.5 8.5 0 1 0 2.6-6.1L3.5 8.5M3.5 4v4.5H8M12 7.5V12l3 2'}]] },
  RefreshCw: { parts: [['path', {d: 'M4 12a8 8 0 0 1 14-5.3L20 9M20 4v5h-5M20 12a8 8 0 0 1-14 5.3L4 15M4 20v-5h5'}]] },
  RotateCw: { parts: [['path', {d: 'M20 12a8 8 0 1 1-2.5-5.8M20 4.5V10h-5.5'}]] },
  TriangleAlert: { parts: [['path', {d: 'M12 4 2.8 19.5h18.4zM12 10v4.5M12 17.5h.01'}]] },
  User: { parts: [['circle', {cx: '12', cy: '8.4', r: '3.6'}], ['path', {d: 'M5.2 20c0-3.6 3-6.2 6.8-6.2s6.8 2.6 6.8 6.2'}]] },
  Ellipsis: { parts: [['circle', {cx: '5.5', cy: '12', r: '1.6'}], ['circle', {cx: '12', cy: '12', r: '1.6'}], ['circle', {cx: '18.5', cy: '12', r: '1.6'}]], fill: true },
  Trash2: { parts: [['path', {d: 'M4.5 6.5h15M9.5 6.5V4.8c0-.7.5-1.3 1.2-1.3h2.6c.7 0 1.2.6 1.2 1.3v1.7M6.5 6.5l.8 12.2c.1 1 .9 1.8 1.9 1.8h5.6c1 0 1.8-.8 1.9-1.8l.8-12.2M10 10.5v6M14 10.5v6'}]] },
  Copy: { parts: [['rect', {x: '8.5', y: '8.5', width: '11', height: '11', rx: '2'}], ['path', {d: 'M15.5 5.5a2 2 0 0 0-2-2h-7a3 3 0 0 0-3 3v7a2 2 0 0 0 2 2'}]] },
  FileText: { parts: [['path', {d: 'M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5z'}], ['path', {d: 'M14 3.5v5h5'}]] },
  Pencil: { parts: [['path', {d: 'M4 20h4L19 9a2.8 2.8 0 0 0-4-4L4 16z'}]] },
  ExternalLink: { parts: [['path', {d: 'M14 4h6v6M20 4l-8 8M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5'}]] },
  ChevronsUpDown: { parts: [['path', {d: 'm7 9.5 5-5 5 5M7 14.5l5 5 5-5'}]] },
  ChevronsDownUp: { parts: [['path', {d: 'm7 4 5 5 5-5M7 20l5-5 5 5'}]] },
  Braces: { parts: [['path', {d: 'M8 4c-2 0-3 1-3 3v2c0 1.5-.8 2.5-2 3 1.2.5 2 1.5 2 3v2c0 2 1 3 3 3M16 4c2 0 3 1 3 3v2c0 1.5.8 2.5 2 3-1.2.5-2 1.5-2 3v2c0 2-1 3-3 3'}]] },
  PanelLeft: { parts: [['rect', {x: '3', y: '4.5', width: '18', height: '15', rx: '3'}], ['path', {d: 'M9.5 4.5v15'}]] },
  SlidersHorizontal: { parts: [['path', {d: 'M4 7h9M17 7h3M4 17h3M11 17h9'}], ['circle', {cx: '15', cy: '7', r: '2'}], ['circle', {cx: '9', cy: '17', r: '2'}]] },
  Settings2: { parts: [['path', {d: 'M4 7h9M17 7h3M4 17h3M11 17h9'}], ['circle', {cx: '15', cy: '7', r: '2'}], ['circle', {cx: '9', cy: '17', r: '2'}]] },
  Link: { parts: [['path', {d: 'M10 14a4.5 4.5 0 0 0 6.4 0l3-3a4.5 4.5 0 0 0-6.4-6.4l-1 1'}], ['path', {d: 'M14 10a4.5 4.5 0 0 0-6.4 0l-3 3a4.5 4.5 0 0 0 6.4 6.4l1-1'}]] },
  Link2Off: { parts: [['path', {d: 'M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-.8.8M14 10a4 4 0 0 0-5.7 0l-3 3A4 4 0 0 0 11 18.7l.8-.8'}], ['path', {d: 'M4 4l16 16'}]] },
  List: { parts: [['path', {d: 'M9 6.5h11M9 12h11M9 17.5h11'}], ['circle', {cx: '4.5', cy: '6.5', r: '1', fill: 'currentColor'}], ['circle', {cx: '4.5', cy: '12', r: '1', fill: 'currentColor'}], ['circle', {cx: '4.5', cy: '17.5', r: '1', fill: 'currentColor'}]] },
  ListOrdered: { parts: [['path', {d: 'M10 6.5h10M10 12h10M10 17.5h10M4 5l1.5-1v5M3.5 14.5c0-.8.7-1.5 1.5-1.5s1.5.6 1.5 1.3c0 1.2-3 2.2-3 3.7h3'}]] },
  TextQuote: { parts: [['path', {d: 'M5 6.5h14M9 12h10M9 17.5h10M5 11v7.5'}]] },
  SquareCode: { parts: [['rect', {x: '3.5', y: '4.5', width: '17', height: '15', rx: '2.5'}], ['path', {d: 'm9.5 10-2 2 2 2M14.5 10l2 2-2 2'}]] },
  Table: { parts: [['rect', {x: '3.5', y: '4.5', width: '17', height: '15', rx: '2.5'}], ['path', {d: 'M3.5 10h17M3.5 15h17M10 10v9.5'}]] },
  Code: { parts: [['path', {d: 'm8.5 7-5 5 5 5M15.5 7l5 5-5 5'}]] },
  CodeXml: { parts: [['path', {d: 'm8.5 7-5 5 5 5M15.5 7l5 5-5 5'}]] },
  Minus: { parts: [['path', {d: 'M4 12h16'}]] },
  Menu: { parts: [['path', {d: 'M4 7h16M4 12h16M4 17h16'}]] },
  BookmarkPlus: { parts: [['path', {d: 'M6 4.5h12v16l-6-4-6 4z'}], ['path', {d: 'M12 8v5M9.5 10.5h5'}]] },
  Bookmark: { parts: [['path', {d: 'M7 4h10a1 1 0 0 1 1 1v15l-6-4-6 4V5a1 1 0 0 1 1-1z'}]] },
  Pause: { parts: [['rect', {x: '6', y: '5', width: '4', height: '14', rx: '1.2'}], ['rect', {x: '14', y: '5', width: '4', height: '14', rx: '1.2'}]], fill: true },
  Play: { parts: [['path', {d: 'M7 4.5v15l12-7.5z'}]], fill: true },
  Shield: { parts: [['path', {d: 'M12 3.5 5 6.5v5c0 4.4 3 7.9 7 9 4-1.1 7-4.6 7-9v-5zM9 12l2 2 4-4'}]] },
  Puzzle: { parts: [['path', {d: 'M10 4.5a2 2 0 1 1 4 0V6h4v4h-1.5a2 2 0 1 0 0 4H18v4h-4v-1.5a2 2 0 1 0-4 0V18H6v-4h1.5a2 2 0 1 0 0-4H6V6h4Z'}]] },
  LogOut: { parts: [['path', {d: 'M14 4.5h3.5a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H14M10 16l-4-4 4-4M6 12h9'}]] },
  Eye: { parts: [['path', {d: 'M2.5 12s3.5-6.5 9.5-6.5 9.5 6.5 9.5 6.5-3.5 6.5-9.5 6.5S2.5 12 2.5 12Z'}], ['circle', {cx: '12', cy: '12', r: '2.8'}]] },
  EyeOff: { parts: [['path', {d: 'M9.9 5.7A9.6 9.6 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a16 16 0 0 1-2.2 3M6.5 6.9C4 8.6 2.5 12 2.5 12s3.5 6.5 9.5 6.5a9.3 9.3 0 0 0 4.6-1.2'}], ['path', {d: 'M10 10a2.8 2.8 0 0 0 4 4'}], ['path', {d: 'm3.5 3.5 17 17'}]] },
  MousePointer2: { parts: [['path', {d: 'M5 4l6 15 2-6 6-2z'}]] },
  BookOpen: { parts: [['path', {d: 'M12 7v14'}], ['path', {d: 'M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z'}]] },
}
