import "react";

// The theme's CSS variables can be set in a style.
declare module "react" {
  interface CSSProperties {
    [variable: `--${string}`]: string | number | undefined;
  }
}
