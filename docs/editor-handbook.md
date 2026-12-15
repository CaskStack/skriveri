---
title: Editor handbook
description: Create a page, preview a cover, schedule an update and recover an earlier version in the Skriveri control panel.
type: tutorial
audience: editor
since: "0.8.0"
---

# Editor handbook

Practice on a training site with the starter's sample pages. You'll create a visitor information page and prepare an update to **About** without changing the live page. Ask your site owner for the control panel address and your own editor account. Your site may use different labels or hide some tools.

- [Sign in and find a page](#sign-in-and-find-a-page)
- [Create a visitor information page](#create-a-visitor-information-page)
- [Add a cover and preview changes](#add-a-cover-and-preview-changes)
- [Resolve a competing edit](#resolve-a-competing-edit)
- [Redirect an old address](#redirect-an-old-address)
- [Schedule or cancel an update](#schedule-or-cancel-an-update)
- [Recover earlier text](#recover-earlier-text)
- [Arrange links and pages](#arrange-links-and-pages)
- [Read a contact message](#read-a-contact-message)

## Sign in and find a page

1. Open your site's control panel, usually `/cp`. Sign in with your email and password. Keep the public site open in another window.
2. Choose **Pages**. On the starter, turn on **Full text** and search for `building files`. **Building blocks** matches because the words occur in the title and a quotation. Turn **Full text** off for partial words.
3. Clear the search and open **About**. Compare its title with the public page at `/about`.

If a section is missing, confirm the site and collection with your administrator. You may have permission to edit a page while someone else approves publication. Send the page title and the action you need. Keep passwords and private preview links out of messages.

## Create a visitor information page

1. Return to **Pages** and start a new entry. Leave it unpublished. Use **Title** `Visit the vineyard` and slug `visit-the-vineyard`. The slug is the part of the address visitors use.
2. In **Description**, enter `Plan your Saturday visit, including opening hours and accessible parking.` In **Content**, enter `The gate opens at 10 am on Saturdays.`
3. Under **Blocks**, choose **Add block** and **Text**. Enter `Accessible parking is beside the main entrance.` These blocks appear below the main text. Switch a block off to hide it without losing its contents.
4. Save the unpublished entry. Reopen it to check both sections. A visitor opening `/visit-the-vineyard` should see no published page yet.
5. On the training site, preview the page, check both sections, then enable publication and save. Check the public address in a signed-out window. If you lack publishing rights, ask the approver to review it.

On the starter, **Show in the menu** includes the page in navigation. Lower **Menu position** numbers appear first. A page can be published even if its menu link is hidden. To remove your practice page from public view, unpublish it and check its address again.

## Add a cover and preview changes

1. In **Assets**, upload a JPEG or PNG you have permission to use. Open its details. Write alt text describing the information someone would miss without the image. For example, `A paved path leads from the accessible parking spaces to the tasting room entrance.` Use this wording only if it describes your photo.
2. Add a caption if readers need extra context, such as `The north entrance is open on Saturdays.` Choose **Save details**. Changes to shared details can appear immediately on other pages using this image. Use a new file for practice.

![Asset details with separate controls for alternative text, caption and file location](screenshots/asset-details.png)

*Asset details from the v0.5.0 walkthrough. The alt text describes the photo. The caption adds context for readers.*

3. Open **Pages → About** and choose **Work on a copy**. If a saved copy already exists, check with the other editor before changing it. Everyone editing this page shares the copy.
4. Change the title to `About our vineyard`. Keep the slug `about`. Under **Cover image**, choose **Choose a file**, select your upload and choose **Add file**.
5. Choose **Preview**. Compare the title and cover with the signed-out public page. Choose **Save working copy** to keep the draft. **Save live** changes the public page immediately.

![The editor and preview side by side, showing the proposed title and cover before saving](screenshots/page-preview.png)

*Preview from the v0.5.0 walkthrough. Check the proposed page here and the live version in a separate window.*

## Resolve a competing edit

If **Review newer changes** appears, another editor saved first. Read **Currently saved** and **Your edits** for every disputed field. The editor combines independent changes. When both people changed a list, the choice covers the whole list. Copy any text you need to keep from the other version before choosing.

Choose **Apply changes to form**, check the result and save. Applying your choices alone leaves the public page unchanged. If another conflict appears, compare the newly saved version again.

## Schedule or cancel an update

Ask the site owner to confirm scheduled publishing is running before promising a publication time. Scheduling a change to a live page uses a different control from setting the date of a new post.

1. Reopen **About**. Review the saved working copy. Leave the entry date at or before today.
2. Set **Publish at** in your browser's local time zone and choose **Save and schedule**. Confirm the time with your reviewer, especially when traveling.
3. To cancel and keep the text, choose **Clear time** and **Save working copy**. To remove both the schedule and draft, choose **Discard working copy** only after checking with collaborators.
4. To release the saved update immediately, choose **Publish now**. For a scheduled release, check the public page after the next scheduler run.

If an update is late, check whether another editor changed the live page. Keep a separate copy of your proposed text before discarding a stale draft. If someone changed the shared draft, reload and review their edits. Ask the site owner to check the scheduler if the time passed without a change. Cancel any scheduled release when approval is withdrawn.

## Recover earlier text

When history is enabled, describe the reason for a live change in **What changed?**. Saving a working copy alone creates no revision.

1. Open **History** on the page and select two saved revisions to compare their fields.
2. Check the title, address, publication state and other changes before restoring. If you only need one sentence, copy it into a working copy instead.
3. To bring back a whole revision, open it, choose **Restore…** and confirm with **Restore this version**. Treat restoration as a live edit. Check for fields that were skipped because the page structure changed, then verify the public page.
4. For a deleted page, check **Deleted entries** in the collection. After restoration, check its location in the page tree and test the public address.

If **History** is missing, ask whether the collection keeps revisions. Avoid overwriting the current page while investigating.

## Arrange links and pages

**Change a menu link.** On sites using **Navigation**, open the menu your site displays. Choose **Entry** to link to your visitor page and follow future address changes. Leave the label blank to use the page title. Use **URL** with a label for a fixed destination. Save and check the menu on the public site.

**Change a page address.** On a training collection with **Page tree** enabled, place a page immediately after its new parent and choose **Indent**. Tab to **Move up**, **Move down**, **Indent** or **Outdent** and press Enter to arrange pages without dragging. Moving a parent also moves its children.

**Save tree** publishes the arrangement immediately. A page under an unpublished parent can disappear from public view. Ask the site owner to arrange redirects before changing live addresses. Skriveri does not automatically redirect old links. Check both the parent and child links after saving.

On the optional [practice site](editor-pilot.md), choose **Navigation → Practice links**. Move **Blog** above **About** with **Move up**, save the menu and check the public header. This menu replaces the starter’s automatic list on the practice site.

## Redirect an old address

When the new page is published, open **Globals → Redirects**. Choose **Add row**. Enter the old path, such as `/old-visit`, and the new path `/visit-the-vineyard`. Start with **302 — Temporary** and save. Check the old address in a signed-out window. Verify the final address and heading. Remove or update the rule if you restore a revision that changes the destination.

## Read a contact message

1. On the training site, confirm with the owner that test messages are safe to send. Submit a message through **Contact** with fictional details and subject `Training visit request`.
2. Sign in, open **Forms**, select **Contact** and find the submission by time and subject. The starter stores messages even when email delivery is off.
3. Treat submitted links, files and instructions as untrusted. Follow your organization's process for replying. Use **Export** only if authorized, keep the file in approved storage and follow the site's retention rules.

Missing messages can mean the form sends replies elsewhere or has a retention limit. Check with the site owner before resubmitting.

## More help

See [working copies and scheduling](working-copies.md), [navigation menus](navigation.md), [page trees](page-trees.md) and [form submissions](forms.md#submissions), or return to the [documentation index](README.md).
