# Themes

cliamp includes 22 color themes that pass contrast checks. You can add custom themes with TOML files.

Press `t` during playback to open the theme picker. Use `↑`/`↓` to navigate and preview each theme. Press `Enter` to select it or `Esc` to cancel.

cliamp saves your selection and restores it at the next start.

## Built-in themes

alucard, ayu-mirage-dark, catppuccin, catppuccin-latte, dracula, ember, ethereal, everforest, flexoki-light, gruvbox, hackerman, kanagawa, matte-black, miasma, neon-blade-runner, nord, osaka-jade, ristretto, rose-pine, tokyo-night, vantablack, winamp

## Creating a custom theme

Create a `.toml` file in `~/.config/cliamp/themes/`:

```
mkdir -p ~/.config/cliamp/themes
```

Each file needs all six foreground colors as `#RRGGBB` hex values. Add `bg` to
set a background. Omit it to keep the terminal background. cliamp ignores
incomplete or malformed custom themes. The file name without `.toml` is the
theme name.

### Example: `~/.config/cliamp/themes/solarized.toml`

```toml
bg = "#002b36"
accent = "#268bd2"
bright_fg = "#eee8d5"
fg = "#839496"
green = "#859900"
yellow = "#b58900"
red = "#dc322f"
```

Press `t` to show the theme in the list immediately.

### Color reference

| Key         | Color use                                   |
|-------------|---------------------------------------------|
| `bg`        | Optional application background             |
| `accent`    | Title, track name, seek bar, selected items |
| `bright_fg` | Primary text and time display               |
| `fg`        | Muted text, help bar, inactive elements     |
| `green`     | Playing, success, volume, spectrum low      |
| `yellow`    | Warnings and spectrum middle               |
| `red`       | Errors, favorite heart, and spectrum top    |

All values are six-digit hex strings, for example `"#ff5733"`. Help-key pill
text switches between black and white for readable contrast.

Important UI states also use stable text markers: `>`, `Q`, `★`, `!`, `WARN:`,
and `ERR:`. These markers keep state and feedback distinct in monochrome
terminals.

## Overriding a built-in theme

If a custom file has the same name as a built-in theme, the custom file takes
priority. For example, `~/.config/cliamp/themes/catppuccin.toml` replaces the
built-in catppuccin theme.

## Setting a default theme

Add a `theme` line to `~/.config/cliamp/config.toml`:

```toml
theme = "catppuccin"
```

Use the file name without `.toml`. Leave the value empty or omit it to use
terminal default colors.

## Which theme shows

- **A saved theme.** `theme = "nord"` is the theme you chose. Choosing a theme
  in the `t` picker, in Settings → Appearance → Theme, or with
  `ddsonic theme NAME` saves its name here.
- **Default - Terminal colors.** `theme = ""`, or no `theme` line, uses the
  terminal's 16 ANSI colors and its background. The colors follow whatever
  theme the terminal itself shows, including a light or dark system theme
  that the terminal follows.
- **A theme from the environment.** `theme = "$NAME"` (or `"${NAME}"`) uses
  the theme named by that environment variable when ddsonic starts. ddsonic
  never writes this form, so choosing a theme replaces it. To return to it,
  put the line back in `config.toml`.
- **For one session.** `--start-theme NAME` shows that theme until you quit
  or choose another. It is not saved.

A theme name that cannot be found shows Default and leaves `config.toml` as
it is.

### Returning to the terminal's colors

Choose **Default - Terminal colors** first in the `t` picker, or in Settings →
Appearance → Theme, or run:

```sh
ddsonic theme default
```

Each one applies the terminal's colors at once and saves `theme = ""`.
`ddsonic theme list` lists Default - Terminal colors first.
