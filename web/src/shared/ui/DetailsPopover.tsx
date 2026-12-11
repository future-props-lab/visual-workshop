import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useSelectPopover } from "./useSelectPopover";
import "./details-popover.css";

/** Native details semantics, with a direct summary and panel anchored above it. */
export function DetailsPopover({
  className,
  children,
  width = 384,
}: {
  className: string;
  children: ReactNode;
  width?: number;
}) {
  const [open, setOpen] = useState(false);
  const details = useRef<HTMLDetailsElement | null>(null);
  const anchor = useRef<HTMLElement | null>(null);
  const panel = useRef<HTMLDivElement | null>(null);
  const attach = useCallback((element: HTMLDetailsElement | null) => {
    details.current = element;
    anchor.current = element?.querySelector(":scope > summary") ?? null;
    panel.current = element?.querySelector(":scope > div") ?? null;
    panel.current?.setAttribute("popover", "manual");
  }, []);

  useSelectPopover(open, anchor, panel, 480, width, "end", "top");

  useEffect(() => {
    if (!open) return;
    const close = () => {
      if (details.current) details.current.open = false;
      setOpen(false);
    };
    const outside = (event: PointerEvent) => {
      const root = details.current;
      if (root && !event.composedPath().includes(root)) close();
    };
    const escape = (event: KeyboardEvent) => {
      // A nested select handles its own Escape first.
      if (event.key !== "Escape" || event.defaultPrevented) return;
      event.preventDefault();
      close();
      anchor.current?.focus();
    };
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("keydown", escape);
    };
  }, [open]);

  return (
    <details className={`details-popover ${className}`} ref={attach} onToggle={(event) => setOpen(event.currentTarget.open)}>
      {children}
    </details>
  );
}
