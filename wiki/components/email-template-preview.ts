import { defineComponent } from 'sourcey';

export const emailTemplatePreview = defineComponent({
  parseProps: () => ({}),
  resolve: ({ children }) => ({ content: children }),
  client: { entry: './components/email-template-preview.client.ts' },
});
