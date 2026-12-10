/**
 * Toro design system components. Styles live in resources/css/system.css; every
 * component here is shown at /design-system. Screens import from this file only.
 */
import { Link } from '@inertiajs/react';
import {
    AlertTriangle,
    Bike,
    Check,
    ChevronDown,
    ChevronLeft,
    ChevronRight,
    Dumbbell,
    Flame,
    Footprints,
    Info,
    Minus,
    Monitor,
    Moon,
    MoreHorizontal,
    Plus,
    Repeat,
    Sun,
    Trophy,
    Waves,
    X,
    XOctagon,
} from 'lucide-react';
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type {
    ButtonHTMLAttributes,
    ComponentType,
    InputHTMLAttributes,
    KeyboardEvent,
    ReactNode,
    SVGProps,
    TextareaHTMLAttributes,
} from 'react';

import toroIcon from '../../images/toro-icon.webp';

export function cx(...classes: Array<string | false | null | undefined>): string {
    return classes.filter(Boolean).join(' ');
}

export type Icon = ComponentType<SVGProps<SVGSVGElement> & { size?: number | string }>;

// Theme

export type ThemeMode = 'light' | 'dark' | 'system';
const THEME_KEY = 'toro-theme';

function systemTheme(): 'light' | 'dark' {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

function readMode(): ThemeMode {
    try {
        const stored = localStorage.getItem(THEME_KEY);
        if (stored === 'light' || stored === 'dark') return stored;
    } catch {
        // Storage can be blocked; fall back to the system theme.
    }
    return 'system';
}

/** The theme lives on <html data-theme>. resources/views/app.html sets it before first paint. */
export function useTheme(): [ThemeMode, (mode: ThemeMode) => void] {
    const [mode, setModeState] = useState<ThemeMode>(() => (typeof window === 'undefined' ? 'system' : readMode()));

    useEffect(() => {
        const apply = () => {
            document.documentElement.dataset.theme = mode === 'system' ? systemTheme() : mode;
        };
        apply();
        if (mode !== 'system') return;
        const query = window.matchMedia('(prefers-color-scheme: dark)');
        query.addEventListener('change', apply);
        return () => query.removeEventListener('change', apply);
    }, [mode]);

    const setMode = useCallback((next: ThemeMode) => {
        try {
            if (next === 'system') localStorage.removeItem(THEME_KEY);
            else localStorage.setItem(THEME_KEY, next);
        } catch {
            // Not persisted; the choice still applies for this visit.
        }
        setModeState(next);
    }, []);

    return [mode, setMode];
}

export function ThemeToggle() {
    const [mode, setMode] = useTheme();

    return (
        <SegmentedControl
            label="Theme"
            value={mode}
            onChange={setMode}
            segments={[
                { value: 'light', label: 'Light', icon: Sun, iconOnly: true },
                { value: 'dark', label: 'Dark', icon: Moon, iconOnly: true },
                { value: 'system', label: 'System', icon: Monitor, iconOnly: true },
            ]}
        />
    );
}

// Buttons

export type ButtonVariant = 'primary' | 'secondary' | 'ink' | 'ghost' | 'danger';
export type Size = 'sm' | 'md' | 'lg';

const finishClass: Record<ButtonVariant, string> = {
    primary: 'ds-gloss-accent',
    secondary: 'ds-gloss',
    ink: 'ds-gloss-ink',
    ghost: 'ds-ghost',
    danger: 'ds-gloss-danger',
};

export function buttonClass(variant: ButtonVariant = 'primary', size: Size = 'md'): string {
    return cx('ds-btn', finishClass[variant], size !== 'md' && `ds-btn--${size}`);
}

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
    variant?: ButtonVariant;
    size?: Size;
    icon?: Icon;
    loading?: boolean;
}

export function Button({
    variant = 'primary',
    size = 'md',
    icon: IconComponent,
    loading = false,
    disabled,
    className,
    children,
    type = 'button',
    ...props
}: ButtonProps) {
    return (
        <button
            type={type}
            disabled={disabled || loading}
            aria-busy={loading || undefined}
            className={cx(buttonClass(variant, size), className)}
            {...props}
        >
            {loading ? <Spinner /> : IconComponent && <IconComponent size={size === 'sm' ? 14 : 16} />}
            {children}
        </button>
    );
}

export function IconButton({
    icon: IconComponent,
    label,
    variant = 'secondary',
    className,
    ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { icon: Icon; label: string; variant?: ButtonVariant }) {
    return (
        <button
            type="button"
            aria-label={label}
            title={label}
            className={cx('ds-icon-btn', finishClass[variant], className)}
            {...props}
        >
            <IconComponent />
        </button>
    );
}

export function Spinner({ className }: { className?: string }) {
    return <span role="status" aria-label="Loading" className={cx('ds-spinner', className)} />;
}

// Badges and small labels

export type Tone = 'neutral' | 'accent' | 'ok' | 'warn' | 'danger';

/** A glossy candy pill in the state's own color. Always a word, never a color alone. */
export function Badge({
    tone = 'neutral',
    icon: IconComponent,
    children,
}: {
    tone?: Tone;
    icon?: Icon;
    children: ReactNode;
}) {
    return (
        <span data-tone={tone} className="ds-badge">
            {IconComponent && <IconComponent />}
            {children}
        </span>
    );
}

/** Personal records get the ember badge with a trophy. */
export function PRBadge({ children = 'PR' }: { children?: ReactNode }) {
    return (
        <Badge tone="accent" icon={Trophy}>
            {children}
        </Badge>
    );
}

export function Count({ children, accent = false }: { children: ReactNode; accent?: boolean }) {
    return <span className={cx('ds-count', accent && 'ds-count--accent')}>{children}</span>;
}

export function Kbd({ children }: { children: ReactNode }) {
    return <kbd className="ds-kbd">{children}</kbd>;
}

// Disciplines: told apart by icon and name, never by color.

export type Discipline = 'lift' | 'run' | 'bike' | 'swim' | 'brick';

export const DISCIPLINES: Record<Discipline, { label: string; icon: Icon }> = {
    lift: { label: 'Lift', icon: Dumbbell },
    run: { label: 'Run', icon: Footprints },
    bike: { label: 'Bike', icon: Bike },
    swim: { label: 'Swim', icon: Waves },
    brick: { label: 'Brick', icon: Repeat },
};

export const DISCIPLINE_KEYS = Object.keys(DISCIPLINES) as Discipline[];

export function DisciplineChip({ discipline }: { discipline: Discipline }) {
    const { label, icon: IconComponent } = DISCIPLINES[discipline];

    return (
        <span className="ds-chip">
            <IconComponent />
            {label}
        </span>
    );
}

// Form controls

export function Field({
    label,
    hint,
    error,
    htmlFor,
    children,
}: {
    label: string;
    hint?: string;
    error?: string;
    htmlFor?: string;
    children: ReactNode;
}) {
    return (
        <div className="flex flex-col gap-1.5">
            <label htmlFor={htmlFor} className="text-[13px] font-medium">
                {label}
            </label>
            {children}
            {error ? (
                <p className="type-caption text-danger">{error}</p>
            ) : (
                hint && <p className="type-caption text-muted">{hint}</p>
            )}
        </div>
    );
}

/** A sunken well. Pass `invalid` to ring it in danger. */
export function Input({
    invalid = false,
    className,
    ...props
}: InputHTMLAttributes<HTMLInputElement> & { invalid?: boolean }) {
    return <input aria-invalid={invalid || undefined} className={cx('ds-input', className)} {...props} />;
}

export function Stepper({
    value,
    onChange,
    step = 1,
    min = 0,
    label,
}: {
    value: number;
    onChange: (value: number) => void;
    step?: number;
    min?: number;
    label: string;
}) {
    return (
        <div role="group" aria-label={label} className="ds-stepper">
            <button
                type="button"
                aria-label={`Decrease ${label}`}
                onClick={() => onChange(Math.max(min, value - step))}
            >
                <Minus size={14} />
            </button>
            <input
                aria-label={label}
                inputMode="decimal"
                value={value}
                onChange={(event) => {
                    const next = Number(event.target.value);
                    if (!Number.isNaN(next)) onChange(next);
                }}
            />
            <button type="button" aria-label={`Increase ${label}`} onClick={() => onChange(value + step)}>
                <Plus size={14} />
            </button>
        </div>
    );
}

/** The composer: a well that grows with its text, with actions in its footer. */
export function Textarea({
    actions,
    className,
    ...props
}: TextareaHTMLAttributes<HTMLTextAreaElement> & { actions?: ReactNode }) {
    return (
        <div className={cx('ds-textarea', className)}>
            <textarea {...props} />
            {actions && <div className="ds-textarea__footer">{actions}</div>}
        </div>
    );
}

export interface SelectOption<T extends string> {
    value: T;
    label: string;
    icon?: Icon;
}

/** Toro's own select: a glossy trigger and a listbox that springs open. Arrow keys, Enter, Escape and type-ahead work. */
export function Select<T extends string>({
    options,
    value,
    onChange,
    label,
    placeholder = 'Select…',
    name,
    className,
}: {
    options: ReadonlyArray<SelectOption<T>>;
    value: T | null;
    onChange: (value: T) => void;
    label: string;
    placeholder?: string;
    name?: string;
    className?: string;
}) {
    const [open, setOpen] = useState(false);
    const [active, setActive] = useState(0);
    const root = useRef<HTMLDivElement>(null);
    const id = useId();
    const selected = options.find((option) => option.value === value);

    useEffect(() => {
        if (!open) return;
        const close = (event: MouseEvent) => {
            if (!root.current?.contains(event.target as Node)) setOpen(false);
        };
        document.addEventListener('mousedown', close);
        return () => document.removeEventListener('mousedown', close);
    }, [open]);

    const show = () => {
        setActive(
            Math.max(
                0,
                options.findIndex((option) => option.value === value),
            ),
        );
        setOpen(true);
    };
    const choose = (index: number) => {
        onChange(options[index].value);
        setOpen(false);
    };

    const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
        if (!open) {
            if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(event.key)) {
                event.preventDefault();
                show();
            }
            return;
        }
        if (event.key === 'Escape' || event.key === 'Tab') {
            setOpen(false);
            return;
        }
        if (event.key.length === 1 && event.key !== ' ') {
            const match = options.findIndex((option) => option.label.toLowerCase().startsWith(event.key.toLowerCase()));
            if (match >= 0) setActive(match);
            return;
        }
        const moves: Record<string, () => void> = {
            ArrowDown: () => setActive((index) => Math.min(options.length - 1, index + 1)),
            ArrowUp: () => setActive((index) => Math.max(0, index - 1)),
            Home: () => setActive(0),
            End: () => setActive(options.length - 1),
            Enter: () => choose(active),
            ' ': () => choose(active),
        };
        const move = moves[event.key];
        if (move) {
            event.preventDefault();
            move();
        }
    };

    const SelectedIcon = selected?.icon;

    return (
        <div ref={root} className={cx('ds-select', className)}>
            <button
                type="button"
                role="combobox"
                aria-label={label}
                aria-haspopup="listbox"
                aria-expanded={open}
                aria-controls={`${id}-list`}
                aria-activedescendant={open ? `${id}-${active}` : undefined}
                className="ds-select__trigger ds-gloss"
                onClick={() => (open ? setOpen(false) : show())}
                onKeyDown={onKeyDown}
            >
                {SelectedIcon && <SelectedIcon size={15} className="text-muted" />}
                <span className={cx('truncate', !selected && 'text-subtle')}>{selected?.label ?? placeholder}</span>
                <ChevronDown size={15} />
            </button>
            {open && (
                <ul id={`${id}-list`} role="listbox" aria-label={label} className="ds-select__menu">
                    {options.map((option, index) => {
                        const OptionIcon = option.icon;
                        return (
                            <li
                                key={option.value}
                                id={`${id}-${index}`}
                                role="option"
                                aria-selected={option.value === value}
                                data-active={index === active || undefined}
                                className="ds-option"
                                onMouseEnter={() => setActive(index)}
                                onMouseDown={(event) => event.preventDefault()}
                                onClick={() => choose(index)}
                            >
                                {OptionIcon && <OptionIcon size={15} />}
                                <span className="truncate">{option.label}</span>
                                {option.value === value && <Check size={15} className="ds-option__check" />}
                            </li>
                        );
                    })}
                </ul>
            )}
            {name && <input type="hidden" name={name} value={value ?? ''} />}
        </div>
    );
}

export function Checkbox({
    label,
    className,
    ...props
}: Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & { label: ReactNode }) {
    return (
        <label className={cx('inline-flex cursor-pointer items-center gap-2.5 text-sm', className)}>
            <input type="checkbox" className="ds-checkbox" {...props} />
            {label}
        </label>
    );
}

export function Switch({
    checked,
    onChange,
    label,
}: {
    checked: boolean;
    onChange: (checked: boolean) => void;
    label: string;
}) {
    return (
        <label className="inline-flex cursor-pointer items-center gap-2.5 text-sm">
            <button
                type="button"
                role="switch"
                aria-checked={checked}
                className="ds-switch"
                onClick={() => onChange(!checked)}
            />
            {label}
        </label>
    );
}

export interface Segment<T extends string> {
    value: T;
    label: string;
    icon?: Icon;
    iconOnly?: boolean;
}

/** A sunken track with an ember thumb that springs to the selected segment. */
export function SegmentedControl<T extends string>({
    label,
    segments,
    value,
    onChange,
}: {
    label: string;
    segments: ReadonlyArray<Segment<T>>;
    value: T;
    onChange: (value: T) => void;
}) {
    const activeIndex = Math.max(
        0,
        segments.findIndex((segment) => segment.value === value),
    );
    const items = useRef<Array<HTMLButtonElement | null>>([]);
    const [thumb, setThumb] = useState<{ left: number; width: number } | null>(null);

    useLayoutEffect(() => {
        const measure = () => {
            const element = items.current[activeIndex];
            if (element) setThumb({ left: element.offsetLeft, width: element.offsetWidth });
        };
        measure();
        const observer = new ResizeObserver(measure);
        items.current.forEach((element) => element && observer.observe(element));
        void document.fonts?.ready.then(measure);
        return () => observer.disconnect();
    }, [activeIndex]);

    return (
        <div role="group" aria-label={label} className="ds-seg">
            {thumb && (
                <span
                    aria-hidden
                    className="ds-seg__thumb"
                    style={{ width: thumb.width, transform: `translateX(${thumb.left}px)` }}
                />
            )}
            {segments.map((segment, index) => {
                const SegmentIcon = segment.icon;
                return (
                    <button
                        key={segment.value}
                        ref={(element) => {
                            items.current[index] = element;
                        }}
                        type="button"
                        aria-pressed={segment.value === value}
                        aria-label={segment.iconOnly ? segment.label : undefined}
                        title={segment.iconOnly ? segment.label : undefined}
                        className={cx('ds-seg__item', segment.iconOnly && 'px-2.5')}
                        onClick={() => onChange(segment.value)}
                    >
                        {SegmentIcon && <SegmentIcon />}
                        {!segment.iconOnly && segment.label}
                    </button>
                );
            })}
        </div>
    );
}

// Containers and data display

/** A glossy slab with a top sheen. Never nest a card in a card. */
export function Card({ children, className }: { children: ReactNode; className?: string }) {
    return <div className={cx('ds-card', className)}>{children}</div>;
}

export function Stat({
    label,
    value,
    unit,
    delta,
    tone = 'ok',
}: {
    label: string;
    value: ReactNode;
    unit?: string;
    delta?: string;
    tone?: Tone;
}) {
    return (
        <div className="flex flex-col items-start gap-1.5">
            <span className="type-label text-muted">{label}</span>
            <span className="flex items-baseline gap-1.5">
                <span className="type-numeral">{value}</span>
                {unit && <span className="font-mono text-sm text-muted">{unit}</span>}
            </span>
            {delta && <Badge tone={tone}>{delta}</Badge>}
        </div>
    );
}

/** Progress as one pill per step: done ones fill in glossy ember, the current one breathes. */
export function Segments({ total, done, label }: { total: number; done: number; label: string }) {
    return (
        <div
            role="progressbar"
            aria-label={label}
            aria-valuenow={done}
            aria-valuemin={0}
            aria-valuemax={total}
            className="ds-segments"
        >
            {Array.from({ length: total }, (_, index) => (
                <span
                    key={index}
                    data-done={index < done || undefined}
                    data-current={index === done || undefined}
                    style={{ animationDelay: index < done ? `${index * 70}ms` : undefined }}
                />
            ))}
        </div>
    );
}

export function Skeleton({ className }: { className?: string }) {
    return <div aria-hidden className={cx('ds-skeleton', className)} />;
}

const toneIcon: Record<Tone, Icon> = {
    neutral: Info,
    accent: Flame,
    ok: Check,
    warn: AlertTriangle,
    danger: XOctagon,
};

/** Banner: a tinted slab for news on the page. Toast: a floating ink pill for a quick confirmation. */
export function Notice({
    tone = 'neutral',
    variant = 'banner',
    title,
    children,
    icon,
    actions,
    onDismiss,
}: {
    tone?: Tone;
    variant?: 'banner' | 'toast';
    title: string;
    children?: ReactNode;
    icon?: Icon;
    actions?: ReactNode;
    onDismiss?: () => void;
}) {
    const IconComponent = icon ?? toneIcon[tone];

    if (variant === 'toast') {
        return (
            <div role="status" className="ds-toast">
                <span data-tone={tone} className="ds-notice__icon">
                    <IconComponent />
                </span>
                <span className="pr-1 text-[13px] font-medium">{title}</span>
                {actions}
                {onDismiss && (
                    <button
                        type="button"
                        aria-label="Dismiss"
                        onClick={onDismiss}
                        className="grid h-6 w-6 cursor-pointer place-items-center rounded-full opacity-60 hover:opacity-100"
                    >
                        <X size={13} />
                    </button>
                )}
            </div>
        );
    }

    return (
        <div role="status" data-tone={tone} className="ds-notice">
            <span className="ds-notice__icon">
                <IconComponent />
            </span>
            <div className="flex min-w-0 flex-1 flex-col gap-0.5 pt-[5px]">
                <p className="text-sm leading-5 font-semibold">{title}</p>
                {children && <div className="type-caption text-muted">{children}</div>}
                {actions && <div className="mt-2.5 flex flex-wrap gap-2">{actions}</div>}
            </div>
            {onDismiss && (
                <button
                    type="button"
                    aria-label="Dismiss"
                    onClick={onDismiss}
                    className="ds-icon-btn ds-ghost -mt-1 -mr-1 h-7 w-7"
                >
                    <X />
                </button>
            )}
        </div>
    );
}

/** Toro's mark. Until the pose kit lands (#13) every mascot moment uses the app icon. */
export function ToroMark({ size = 32, className }: { size?: number; className?: string }) {
    return (
        <img
            src={toroIcon}
            alt="Toro"
            width={size}
            height={size}
            className={cx('shrink-0 rounded-[24%] shadow-[0_2px_8px_rgb(0_0_0/0.25)]', className)}
            style={{ width: size, height: size }}
        />
    );
}

export function EmptyState({
    title,
    description,
    action,
}: {
    title: string;
    description?: string;
    action?: ReactNode;
}) {
    return (
        <div className="flex flex-col items-center gap-3 px-6 py-10 text-center">
            <ToroMark size={56} />
            <div className="flex flex-col gap-1">
                <p className="type-heading">{title}</p>
                {description && <p className="type-body max-w-xs text-muted">{description}</p>}
            </div>
            {action}
        </div>
    );
}

// Navigation

export function NavItem({
    href,
    icon: IconComponent,
    label,
    count,
    active = false,
}: {
    href: string;
    icon: Icon;
    label: string;
    count?: number;
    active?: boolean;
}) {
    return (
        <Link href={href} aria-current={active ? 'page' : undefined} className="ds-nav-item">
            <IconComponent size={16} />
            <span className="flex-1 truncate">{label}</span>
            {count !== undefined && <Count accent={active}>{count}</Count>}
        </Link>
    );
}

/** Page numbers with gaps: 1 2 [3] 4 … 24. */
function pageList(page: number, pages: number): Array<number | 'gap'> {
    if (pages <= 7) return Array.from({ length: pages }, (_, i) => i + 1);
    const items: Array<number | 'gap'> = [1];
    const start = Math.max(2, page - 1);
    const end = Math.min(pages - 1, page + 1);
    if (start > 2) items.push('gap');
    for (let p = start; p <= end; p++) items.push(p);
    if (end < pages - 1) items.push('gap');
    items.push(pages);
    return items;
}

export function Pagination({
    page,
    pages,
    onChange,
}: {
    page: number;
    pages: number;
    onChange: (page: number) => void;
}) {
    return (
        <nav aria-label="Pagination" className="flex items-center gap-1">
            <button
                type="button"
                className="ds-page"
                disabled={page <= 1}
                aria-label="Previous page"
                onClick={() => onChange(page - 1)}
            >
                <ChevronLeft size={16} />
            </button>
            {pageList(page, pages).map((item, index) =>
                item === 'gap' ? (
                    <span key={`gap-${index}`} className="ds-page cursor-default">
                        …
                    </span>
                ) : (
                    <button
                        key={item}
                        type="button"
                        className="ds-page"
                        aria-current={item === page ? 'page' : undefined}
                        onClick={() => onChange(item)}
                    >
                        {item}
                    </button>
                ),
            )}
            <button
                type="button"
                className="ds-page"
                disabled={page >= pages}
                aria-label="Next page"
                onClick={() => onChange(page + 1)}
            >
                <ChevronRight size={16} />
            </button>
        </nav>
    );
}

export interface MenuItem {
    label: string;
    icon?: Icon;
    danger?: boolean;
    onSelect: () => void;
}

export function DropdownMenu({ label, items, trigger }: { label: string; items: MenuItem[]; trigger?: ReactNode }) {
    const [open, setOpen] = useState(false);
    const root = useRef<HTMLDivElement>(null);
    const menuId = useId();

    useEffect(() => {
        if (!open) return;
        const onPointer = (event: MouseEvent) => {
            if (!root.current?.contains(event.target as Node)) setOpen(false);
        };
        const onKey = (event: globalThis.KeyboardEvent) => {
            if (event.key === 'Escape') setOpen(false);
        };
        document.addEventListener('mousedown', onPointer);
        document.addEventListener('keydown', onKey);
        return () => {
            document.removeEventListener('mousedown', onPointer);
            document.removeEventListener('keydown', onKey);
        };
    }, [open]);

    return (
        <div ref={root} className="relative inline-block">
            <button
                type="button"
                aria-haspopup="menu"
                aria-expanded={open}
                aria-controls={menuId}
                aria-label={trigger ? undefined : label}
                className={trigger ? buttonClass('secondary') : 'ds-icon-btn ds-gloss'}
                onClick={() => setOpen((value) => !value)}
            >
                {trigger ?? <MoreHorizontal />}
            </button>
            {open && (
                <div
                    id={menuId}
                    role="menu"
                    aria-label={label}
                    className="ds-menu absolute top-full left-0 z-20 mt-1.5"
                >
                    {items.map((item) => (
                        <button
                            key={item.label}
                            type="button"
                            role="menuitem"
                            className={cx('ds-menu__item', item.danger && 'ds-menu__item--danger')}
                            onClick={() => {
                                setOpen(false);
                                item.onSelect();
                            }}
                        >
                            {item.icon && <item.icon />}
                            {item.label}
                        </button>
                    ))}
                </div>
            )}
        </div>
    );
}

// Training

/** One day in the training calendar: the date plus an icon per planned discipline. */
export function CalendarDay({
    day,
    disciplines = [],
    today = false,
    outside = false,
}: {
    day: number;
    disciplines?: Discipline[];
    today?: boolean;
    outside?: boolean;
}) {
    return (
        <div className={cx('ds-day', outside && 'opacity-40')} data-today={today || undefined}>
            <span className="font-mono text-xs font-medium tabular">{day}</span>
            <span className="flex gap-1.5">
                {disciplines.map((discipline, index) => {
                    const { label, icon: IconComponent } = DISCIPLINES[discipline];
                    return <IconComponent key={`${discipline}-${index}`} size={14} aria-label={label} />;
                })}
            </span>
        </div>
    );
}
