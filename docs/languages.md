# Other languages

Participants can read a study, answer its questions and give consent in another language. Staff pages are in English.

A page has two kinds of words. The kit's own words, such as "Your name", come from a language file. Your words, such as the consent form, are translated by you.

## Translate a study or panel

1. Open the study's **Languages** tab, or the panel's page, and choose a language.
2. Translate each text. The English is shown above each box.
3. Ask someone fluent to check it, above all the consent form.

A page is offered in a language only when every word on it is translated. If you change the English, that page goes back to English until you translate the new words. Each survey is its own page.

The kit does not translate for you, and sends nothing to a translation service.

## What is recorded

- The language each person last used. Their page opens in it, and a reminder uses it if there is wording for it.
- With consent given in another language, the words of the form as that person saw them. Both are in the person's export.
- Choices are stored in English, so answers can be compared. Free text is kept as written.

## Reminders

In Settings, **Message wording**, add wording in the language and tick "Use this for automatic session reminders". Without it, people get the English one.

## Welsh

Welsh comes with the kit. It was written by an AI assistant and **has not been checked by a Welsh speaker**. Have it checked before you rely on it. Corrections are welcome in `internal/lang/cy.json`.

## Add a language, or replace one

1. Run `participants phrases > fr.json` for a blank file.
2. Fill in `code` (such as `fr`), `name` (the language's name in itself), the days, months, `moment` and every phrase. Set `dir` to `rtl` for a language written from right to left.
3. Put it in a folder called `languages` inside the data folder, and restart the kit.

A file with a gap is not used, and the log says what is missing. After an upgrade, look in the log in case there are new phrases. A file with the code `cy` replaces the Welsh that comes with the kit.

Languages written from right to left are supported in the page, but have not been tested with people who read them.
