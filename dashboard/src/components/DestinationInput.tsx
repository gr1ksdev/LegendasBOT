import { destinationState } from "../lib/buttonDestination";

/* Caixa de destino de botão, igual em todo lugar (extras do post e
 * botões do canal): placeholder "Link ou @username", inválido só
 * deixa a caixa vermelha (sem texto de erro), válido/vazio normal. */

interface Props {
  value: string;
  onChange: (value: string) => void;
  ariaLabel: string;
  className?: string;
}

export function DestinationInput({ value, onChange, ariaLabel, className = "" }: Props) {
  const invalid = destinationState(value) === "invalid";
  return (
    <input
      type="text"
      inputMode="url"
      autoComplete="off"
      autoCapitalize="none"
      spellCheck={false}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      placeholder="Link ou @username"
      aria-label={ariaLabel}
      aria-invalid={invalid || undefined}
      className={`w-full font-semibold text-[var(--text)] outline-none placeholder:text-[var(--dim)] ${
        invalid
          ? "ring-2 ring-[var(--error-accent)] focus:ring-2 focus:ring-[var(--error-accent)]"
          : "focus:ring-2 focus:ring-[var(--accent)]"
      } ${className}`}
    />
  );
}
