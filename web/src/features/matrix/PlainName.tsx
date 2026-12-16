/**
 * A name written by a stranger. It is text and nothing else: no link, no markdown, no markup. The element
 * isolates its direction and breaks long words, so it cannot push the layout or flip what stands next to it.
 */
export function PlainName({ children }: { children: string }) {
  return (
    <bdi dir="auto" className="plain-name">
      {children}
    </bdi>
  );
}
