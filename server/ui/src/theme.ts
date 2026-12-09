// Loaded with a plain <script> in <head> of both pages (no defer), so the theme is
// set before anything is drawn.
import { applyTheme, getThemePref, watchSystemTheme } from './lib/theme';

applyTheme(getThemePref());
watchSystemTheme();
