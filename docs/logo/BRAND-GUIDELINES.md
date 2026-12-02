# Guía de Marca — `limitly` (*Limit L*)

**Concepto:** Una `L` arquitectónica monocroma (~85 % del peso visual) cuyo pie horizontal termina en un corte exacto a **45°** frente a un prisma de cinco estratos con los colores identitarios de los cinco proveedores de CLI de IA compatibles (**Claude Code · Codex · Antigravity · Grok · GitHub Copilot**). Mantiene la sobriedad monocroma del panel de terminal y reserva el color exclusivamente para los cinco proveedores.

---

## 1. Paleta oficial

### Base monocroma (85 % del sistema)

| Nombre | HEX | RGB | CMYK (aprox.) | Uso |
|---|---|---|---|---|
| **Ink / Background** | `#161616` | `22, 22, 22` | `75 · 68 · 67 · 84` | Fondo de página y `L` principal sobre fondo claro (`color-light`) |
| **Terminal Surface** | `#191919` | `25, 25, 25` | `74 · 67 · 66 · 80` | Fondo de tarjetas, iconos de app (`tile-dark`) y favicon |
| **Off-White** | `#EAECF0` | `234, 236, 240` | `7 · 5 · 3 · 0` | `L` y wordmark principal sobre fondo oscuro (`color-dark`) |
| **Pure Black** | `#000000` | `0, 0, 0` | `0 · 0 · 0 · 100` | Impresión monocroma / documentos en 1 tinta (`*-black`) |
| **Pure White** | `#FFFFFF` | `255, 255, 255` | `0 · 0 · 0 · 0` | Negativo 1 tinta sobre oscuro (`*-white`, adelgazado `-2u` por irradiación) |

### Prisma de proveedores (15 % de acento, orden canónico de arriba abajo)

| Orden | Proveedor | HEX | RGB | CMYK (aprox.) |
|---:|---|---|---|---|
| 1 | **Claude Code** | `#D97757` | `217, 119, 87` | `10 · 63 · 68 · 0` |
| 2 | **Codex** | `#10A37F` | `16, 163, 127` | `82 · 11 · 63 · 0` |
| 3 | **Antigravity** | `#60A5FA` | `96, 165, 250` | `60 · 28 · 0 · 0` |
| 4 | **Grok** | `#FACC15` | `250, 204, 21` | `2 · 16 · 96 · 0` |
| 5 | **GitHub Copilot** | `#F0489E` | `240, 72, 158` | `0 · 84 · 12 · 0` |

---

## 2. Variantes y cuándo usar cada una

| Archivo / Carpeta | Cuándo usarla |
|---|---|
| `svg/symbol/limitly-symbol-color-dark.svg` | Símbolo principal sobre fondos `#161616` / `#191919` / oscuros (`≥ 32 px`). |
| `svg/symbol/limitly-symbol-color-light.svg` | Símbolo principal sobre blanco o fondos claros (`≥ 32 px`). |
| `svg/symbol/limitly-symbol-black.svg` / `white.svg` | Versiones a 1 tinta. `white` incluye compensación óptica (`-2u`) para evitar engrosamiento en negativo. |
| `svg/symbol/limitly-symbol-currentcolor.svg` | Cabeceras UI/HTML donde el icono hereda `currentColor` del tema. |
| `svg/symbol/limitly-symbol-*small*.svg` | Tamaños pequeños (**16–24 px**): trazo más grueso, canal más ancho y alineado a rejilla de `16u`. |
| `svg/lockup-horizontal/limitly-horizontal-*.svg` | Cabeceras web, README (`dark`/`light`), documentación y banners (`852×256`). |
| `svg/lockup-stacked/limitly-stacked-*.svg` | Formatos cuadrados o verticales, tarjetas y presentaciones (`384×344`). |
| `svg/wordmark/limitly-wordmark-*.svg` | Solo tipografía personalizada en trazados (sin `<text>`). |
| `web/` (`favicon.svg`, `favicon.ico`, `apple-touch-icon.png`, `icon-*.png`) | Set web y PWA completo (`favicon-16.png` usa retícula exacta `1 px` por proveedor). |
| `png/social-and-tiles/social-banner-1280x640.png` | Imagen social Open Graph / GitHub Social Preview (`1280×640`). |

---

## 3. Área de respeto y tamaños mínimos

- **Área de respeto (clear space):** Mantener al menos **`0.5×` el ancho del trazo vertical de la `L`** (`30u` en el lienzo de `256`, equivalente a la mitad del grosor del asta) libre alrededor de toda la marca.
- **Tamaño mínimo recomendado:**
  - Símbolo solo: **16 px** (usando las variantes `*-small` o `favicon-16.png`) / **5 mm** en impresión.
  - Lockup horizontal: **100 px de ancho** (en pantalla) / **25 mm** en impresión.
  - Lockup apilado: **64 px de ancho** / **18 mm** en impresión.

---

## 4. Qué evitar

- No reordenar ni sustituir los cinco colores del prisma ni añadir gradientes o sombras.
- No usar `color-dark` sobre blanco ni `color-light` sobre negro (`L` desaparecería contra el fondo).
- No estirar ni distorsionar proporciones, ni recrear el wordmark con una fuente sin ajustar (los trazados finales están dibujados con terminal `t` a 45° y kerning óptico propio).
- No colocar el prisma por debajo de `32 px` usando la versión estándar; usar siempre las versiones `*-small` / `favicon-16`.

---

## 5. Integración rápida en README (modo claro y oscuro)

```html
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/logo/svg/lockup-horizontal/limitly-horizontal-color-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/logo/svg/lockup-horizontal/limitly-horizontal-color-light.svg">
  <img alt="limitly" src="docs/logo/svg/lockup-horizontal/limitly-horizontal-color-light.svg" width="280">
</picture>
```
