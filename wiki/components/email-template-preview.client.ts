export default function mount(root: HTMLElement) {
  const frame = root.querySelector('iframe');
  if (!frame) return;

  let observer: ResizeObserver | undefined;

  const fitEmail = () => {
    observer?.disconnect();
    const body = frame.contentDocument?.body;
    if (!body) return;

    const resize = () => {
      const height = Math.max(body.scrollHeight, Math.ceil(body.getBoundingClientRect().height));
      if (height > 0 && frame.height !== String(height)) frame.height = String(height);
    };

    resize();
    observer = new ResizeObserver(resize);
    observer.observe(body);
  };

  frame.addEventListener('load', fitEmail);
  if (frame.contentDocument?.readyState === 'complete') fitEmail();

  return () => {
    frame.removeEventListener('load', fitEmail);
    observer?.disconnect();
  };
}
