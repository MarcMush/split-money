document.addEventListener("change", (event) => {
  const familyDate = event.target.closest("[data-family-date]");
  if (familyDate) {
    const date = familyDate.dataset.familyDate;
    document
      .querySelectorAll(`[data-person-date="${date}"]`)
      .forEach((personCheckbox) => {
        personCheckbox.checked = familyDate.checked;
      });
    familyDate.indeterminate = false;
  }

  const personDate = event.target.closest("[data-person-date]");
  if (personDate) {
    const date = personDate.dataset.personDate;
    const familyCheckbox = document.querySelector(
      `[data-family-date="${date}"]`
    );
    if (familyCheckbox) {
      const personCheckboxes = Array.from(
        document.querySelectorAll(`[data-person-date="${date}"]`)
      );
      const checkedCount = personCheckboxes.filter(
        (checkbox) => checkbox.checked
      ).length;
      familyCheckbox.checked = checkedCount === personCheckboxes.length;
      familyCheckbox.indeterminate =
        checkedCount > 0 && checkedCount < personCheckboxes.length;
    }
  }

  const togetherDate = event.target.closest("[data-together-date]");
  if (togetherDate) {
    const count = togetherDate
      .closest("[data-family-attendance]")
      ?.querySelector(`[name="family_count_${togetherDate.dataset.togetherDate}"]`);
    if (count) {
      count.disabled = !togetherDate.checked;
    }
  }

  const toggle = event.target.closest("[data-separate-toggle]");
  if (toggle) {
    const form = toggle.closest("[data-family-form]");
    const count = form.querySelector("[data-member-count]");
    const roster = form.querySelector("[data-member-roster]");

    if (count) {
      count.hidden = toggle.checked;
    }
    if (roster) {
      roster.hidden = !toggle.checked;
      roster.querySelectorAll("input[name='member_name']").forEach((input) => {
        input.required = toggle.checked;
      });
    }
  }

  const familyToggle = event.target.closest("[data-family-toggle]");
  if (familyToggle) {
    const details = familyToggle
      .closest("[data-family-participation]")
      .querySelector("[data-family-details]");
    if (details) {
      details.hidden = !familyToggle.checked;
    }
  }
});

document.addEventListener("DOMContentLoaded", () => {
  document.querySelectorAll("[data-mixed='true'][data-family-date]").forEach((checkbox) => {
    checkbox.indeterminate = true;
  });
  document.querySelectorAll("[data-together-date]").forEach((checkbox) => {
    const count = document.querySelector(
      `[name="family_count_${checkbox.dataset.togetherDate}"]`
    );
    if (count) {
      count.disabled = !checkbox.checked;
    }
  });
});

document.addEventListener("click", (event) => {
  const addMember = event.target.closest("[data-add-member]");
  if (addMember) {
    const roster = addMember.closest("[data-member-roster]");
    const rows = roster.querySelector("[data-member-rows]");
    const firstRow = rows.querySelector("[data-member-row]");
    if (!firstRow) {
      return;
    }

    const row = firstRow.cloneNode(true);
    row.querySelectorAll("input").forEach((input) => {
      input.value = input.name === "member_weight" ? "1" : "";
    });

    let removeButton = row.querySelector("[data-remove-member]");
    if (!removeButton) {
      removeButton = document.createElement("button");
      removeButton.type = "button";
      removeButton.className = "link danger";
      removeButton.dataset.removeMember = "";
      removeButton.textContent = roster.dataset.removeMemberLabel || "";
      row.appendChild(removeButton);
    }

    rows.appendChild(row);
    row.querySelector("input[name='member_name']")?.focus();
    return;
  }

  const removeMember = event.target.closest("[data-remove-member]");
  if (removeMember) {
    removeMember.closest("[data-member-row]")?.remove();
  }
});
