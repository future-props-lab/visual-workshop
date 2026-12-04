import { createElement as h, useEffect, useId, useRef, useState } from "react";
import { Check, ChevronDown, Search } from "lucide-react";
export interface ModelOption {
  value: string;
  label: string;
  description?: string;
}
/** Styled listbox shared by the three model fields; keeps native keyboard affordances. */
export function ModelPicker({
  label,
  value,
  options,
  onChange,
  disabled = false,
}: {
  label: string;
  value: string;
  options: ModelOption[];
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const id = useId(),
    root = useRef<HTMLDivElement>(null),
    trigger = useRef<HTMLButtonElement>(null),
    search = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false),
    [query, setQuery] = useState(""),
    [active, setActive] = useState(0),
    [placement, setPlacement] = useState({ left: 0, top: 0, width: 300 });
  const selected = options.find((o) => o.value === value),
    filtered = options.filter((o) =>
      (o.label + " " + (o.description || ""))
        .toLocaleLowerCase()
        .includes(query.toLocaleLowerCase()),
    );
  function close(focus = false) {
    setOpen(false);
    if (focus) trigger.current?.focus();
  }
  function show(last = false) {
    const box = trigger.current?.getBoundingClientRect();
    if (!box) return;
    const width = Math.min(Math.max(box.width, 300), window.innerWidth - 24);
    setPlacement({
      left: Math.max(12, Math.min(box.left, window.innerWidth - width - 12)),
      top:
        box.bottom + 280 > window.innerHeight
          ? Math.max(12, box.top - 280)
          : box.bottom + 6,
      width,
    });
    setQuery("");
    setActive(
      last
        ? options.length - 1
        : Math.max(
            0,
            options.findIndex((o) => o.value === value),
          ),
    );
    setOpen(true);
  }
  function choose(option: ModelOption) {
    onChange(option.value);
    close(true);
  }
  useEffect(() => {
    if (!open) return;
    search.current?.focus();
    const outside = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) close();
    };
    const resize = () => close();
    document.addEventListener("pointerdown", outside);
    window.addEventListener("resize", resize);
    return () => {
      document.removeEventListener("pointerdown", outside);
      window.removeEventListener("resize", resize);
    };
  }, [open]);
  useEffect(() => {
    if (open)
      document
        .getElementById(id + "-" + active)
        ?.scrollIntoView?.({ block: "nearest" });
  }, [active, open, id]);
  function keys(e: any) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close(true);
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setActive((i) =>
        Math.max(
          0,
          Math.min(filtered.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)),
        ),
      );
    } else if (e.key === "Home") {
      e.preventDefault();
      setActive(0);
    } else if (e.key === "End") {
      e.preventDefault();
      setActive(filtered.length - 1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (filtered[active]) choose(filtered[active]);
    } else if (e.key === "Tab") close();
  }
  return h(
    "div",
    {
      className: "fpl-picker",
      ref: root,
      onBlur: (e: any) => {
        if (!e.currentTarget.contains(e.relatedTarget)) close();
      },
    },
    h(
      "button",
      {
        ref: trigger,
        type: "button",
        className: "fpl-picker-trigger",
        disabled,
        "aria-label": label,
        "aria-haspopup": "listbox",
        "aria-expanded": open,
        "aria-controls": open ? id : undefined,
        onClick: () => (open ? close() : show()),
        onKeyDown: (e: any) => {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            show(e.key === "ArrowUp");
          }
        },
      },
      h(
        "span",
        { className: "fpl-picker-label" },
        selected?.label || "所选模型不可用",
      ),
      h(ChevronDown, {
        size: 14,
        strokeWidth: 1.7,
        className: open ? "fpl-chevron-open" : "",
      }),
    ),
    open
      ? h(
          "div",
          { className: "fpl-picker-menu", style: placement },
          h(
            "div",
            { className: "fpl-picker-search" },
            h(Search, { size: 14, strokeWidth: 1.6 }),
            h("input", {
              ref: search,
              value: query,
              placeholder: "搜索模型或配置…",
              role: "combobox",
              "aria-label": "搜索" + label,
              "aria-controls": id,
              "aria-expanded": true,
              "aria-autocomplete": "list",
              "aria-activedescendant": filtered[active]
                ? id + "-" + active
                : undefined,
              onChange: (e: any) => {
                setQuery(e.target.value);
                setActive(0);
              },
              onKeyDown: keys,
            }),
          ),
          h(
            "div",
            {
              className: "fpl-picker-options",
              role: "listbox",
              id,
              "aria-label": label,
            },
            ...filtered.map((option, index) =>
              h(
                "div",
                {
                  role: "option",
                  id: id + "-" + index,
                  key: option.value,
                  "aria-selected": option.value === value,
                  className:
                    "fpl-picker-option" +
                    (active === index ? " is-active" : ""),
                  onPointerMove: () => setActive(index),
                  onMouseDown: (e: any) => e.preventDefault(),
                  onClick: () => choose(option),
                },
                h(
                  "div",
                  { className: "fpl-picker-option-text" },
                  h("span", {}, option.label),
                  option.description
                    ? h("small", {}, option.description)
                    : null,
                ),
                option.value === value
                  ? h(Check, { size: 15, strokeWidth: 1.8 })
                  : null,
              ),
            ),
            !filtered.length
              ? h("div", { className: "fpl-picker-empty" }, "没有匹配的配置")
              : null,
          ),
        )
      : null,
  );
}
