// Product-grid helpers: category tile icons and the column layout.

// Category tile icons, cycled in order.
export const TILE_ICONS: string[] = [
  'cart',
  'basket',
  'cup',
  'bottle',
  'spray',
  'gift',
  'sparkle',
  'drumstick',
  'loaf',
  'bottle',
];

// grid_columns is a density hint, not a literal count: on a wide fullscreen
// till 4 fixed columns would make each tile ~350px wide. Translate it to a
// minimum tile width and let auto-fill use the space - tiles stay roughly
// finger-sized on any display.
export function gridColumns(cols: number): string {
  const min = cols > 0 ? Math.max(96, Math.round(640 / cols)) : 150;
  return `grid-template-columns: repeat(auto-fill, minmax(${min}px, 1fr));`;
}
