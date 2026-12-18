import { onMounted, onBeforeUnmount, ref } from 'vue';

// Presentation only: do not clear backend error state or suppress a new action.
export function useTransientError() {
  const error = ref('');
  let timer: ReturnType<typeof setTimeout> | undefined;
  const sources = new Map<string, string>();

  function dismiss() {
    clearTimeout(timer);
    timer = undefined;
    error.value = '';
  }
  function show(message: string) {
    dismiss();
    if (!message) return;
    error.value = message;
    timer = setTimeout(dismiss, 2800);
  }
  // Persistent backend status must not resurrect a dismissed notification on
  // every polling response. A changed or recovered-and-repeated error can show.
  function track(source: string, message: string) {
    const previous = sources.get(source);
    if (previous === message) return;
    sources.set(source, message);
    if (message) show(message);
  }

  // Capture the click without cancelling it. Removing a notification on
  // pointerdown could move the target before its normal click is dispatched.
  onMounted(() => document.addEventListener('click', dismiss, true));
  onBeforeUnmount(() => {
    document.removeEventListener('click', dismiss, true);
    dismiss();
    sources.clear();
  });
  return { error, show, dismiss, track };
}
