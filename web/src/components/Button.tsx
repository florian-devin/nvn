import type { ButtonHTMLAttributes } from "react";
import styles from "./Button.module.css";

export type ButtonVariant = "primary" | "secondary" | "ghost" | "icon" | "danger";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: 46 | 40 | 36 | 32;
}

/** Button variants of specs/ui/components.md. Icon buttons need aria-label. */
export function Button({
  variant = "secondary",
  size = 36,
  className,
  type = "button",
  ...rest
}: ButtonProps) {
  if (variant === "icon" && !rest["aria-label"]) {
    throw new Error("icon buttons need an aria-label");
  }
  const classes = [styles.button, styles[variant], styles[`size${size}`], className]
    .filter(Boolean)
    .join(" ");
  return <button type={type} className={classes} {...rest} />;
}
