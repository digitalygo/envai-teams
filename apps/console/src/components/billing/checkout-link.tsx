export type CheckoutLinkProps = {
  href: string;
  label: string;
};

export function CheckoutLink({ href, label }: CheckoutLinkProps) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="inline-flex h-11 items-center justify-center gap-2 rounded-lg bg-accent-fill px-5 text-base font-medium text-accent-contrast transition-[background-color,color,border-color,transform] duration-150 hover:bg-accent-fill-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page motion-safe:active:scale-[0.96]"
    >
      {label}
    </a>
  );
}
