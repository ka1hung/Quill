import { I18nProvider, useI18n } from "./i18n";

function Shell() {
  const { t } = useI18n();
  return <div className="flex h-full flex-col bg-white text-neutral-900" aria-label={t("app.name")} />;
}

function App() {
  return (
    <I18nProvider>
      <Shell />
    </I18nProvider>
  );
}

export default App;
