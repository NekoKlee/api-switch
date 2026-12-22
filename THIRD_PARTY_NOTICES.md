# Third-Party Notices

API Switch source code is released under the MIT License (`LICENSE`). When building or distributing compiled binaries, note the licenses of the bundled third-party dependencies and assets:

## Go Dependencies (`go.mod`)

- `github.com/wailsapp/wails/v2` — MIT License
- `github.com/google/uuid` — BSD-3-Clause
- `github.com/pelletier/go-toml/v2` — MIT License
- `gopkg.in/yaml.v3` — MIT / Apache-2.0
- `golang.org/x/sys`, `golang.org/x/crypto`, `golang.org/x/net`, `golang.org/x/text` — BSD-3-Clause

## Frontend Dependencies (`frontend/package.json` / `frontend/package-lock.json`)

- `react`, `react-dom` — MIT License
- `framer-motion` — MIT License
- `lucide-react` — ISC License
- `zustand` — MIT License
- `tailwindcss`, `vite`, `typescript` — MIT / Apache-2.0 (see `frontend/package-lock.json` for transitive packages, including BSD and CC BY 4.0 data packages)

## Application Icon Assets

- `build/appicon.png` and `build/windows/icon.ico` are currently default Wails template icons. Replace them with your own icon artwork before distributing signed or branded executables.
