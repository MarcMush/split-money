document.addEventListener("change", (event) => {
  const seriesToggle = event.target.closest("[data-event-series-toggle]");
  if (seriesToggle) {
    seriesToggle.indeterminate = false;
    const series = seriesToggle.closest("[data-event-series]");
    series.querySelectorAll("[data-event-series-item]").forEach((item) => {
      item.checked = seriesToggle.checked;
    });
  }

  const seriesItem = event.target.closest("[data-event-series-item]");
  if (seriesItem) {
    const series = seriesItem.closest("[data-event-series]");
    const items = Array.from(series.querySelectorAll("[data-event-series-item]"));
    const selected = items.filter((item) => item.checked).length;
    const toggle = series.querySelector("[data-event-series-toggle]");
    toggle.checked = selected === items.length;
    toggle.indeterminate = selected > 0 && selected < items.length;
  }

  const familyEvent = event.target.closest("[data-family-event]");
  if (familyEvent) {
    const eventID = familyEvent.dataset.familyEvent;
    document.querySelectorAll(`[data-person-event="${eventID}"]`).forEach((personCheckbox) => {
      personCheckbox.checked = familyEvent.checked;
    });
    familyEvent.indeterminate = false;
  }

  const personEvent = event.target.closest("[data-person-event]");
  if (personEvent) {
    const eventID = personEvent.dataset.personEvent;
    const familyCheckbox = document.querySelector(`[data-family-event="${eventID}"]`);
    if (familyCheckbox) {
      const personCheckboxes = Array.from(
        document.querySelectorAll(`[data-person-event="${eventID}"]`)
      );
      const checkedCount = personCheckboxes.filter(
        (checkbox) => checkbox.checked
      ).length;
      familyCheckbox.checked = checkedCount === personCheckboxes.length;
      familyCheckbox.indeterminate =
        checkedCount > 0 && checkedCount < personCheckboxes.length;
    }
  }

  const togetherEvent = event.target.closest("[data-together-event]");
  if (togetherEvent) {
    const weight = document.querySelector(
      `[name="family_weight_${togetherEvent.dataset.togetherEvent}"]`
    );
    if (weight) {
      weight.disabled = !togetherEvent.checked;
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
    const participation = familyToggle.closest("[data-family-participation]");
    const details = participation.querySelector("[data-family-details]");
    if (details) {
      details.hidden = !familyToggle.checked;
      details.querySelectorAll("input").forEach((input) => {
        input.disabled = !familyToggle.checked;
      });
    }
    familyToggle.indeterminate = false;
    if (familyToggle.checked) {
      participation
        .querySelectorAll("input[name^='person_selected_']")
        .forEach((input) => {
          input.checked = true;
        });
    } else {
      participation
        .querySelectorAll("input[name^='person_selected_']")
        .forEach((input) => {
          input.checked = false;
        });
    }
  }

  const personToggle = event.target.closest("input[name^='person_selected_']");
  if (personToggle) {
    const participation = personToggle.closest("[data-family-participation]");
    const familyCheckbox = participation.querySelector("[data-family-toggle]");
    const personCheckboxes = Array.from(
        participation.querySelectorAll("input[name^='person_selected_']")
    );
    const checkedCount = personCheckboxes.filter((checkbox) => checkbox.checked).length;
    familyCheckbox.checked = checkedCount > 0;
    familyCheckbox.indeterminate =
        checkedCount > 0 && checkedCount < personCheckboxes.length;
  }
});

document.addEventListener("DOMContentLoaded", () => {
  document.querySelectorAll("[data-mixed='true'][data-family-event]").forEach((checkbox) => {
    checkbox.indeterminate = true;
  });
  document.querySelectorAll("[data-mixed='true'][data-family-toggle]").forEach((checkbox) => {
    checkbox.indeterminate = true;
  });
  document.querySelectorAll("[data-together-event]").forEach((checkbox) => {
    const weight = document.querySelector(
      `[name="family_weight_${checkbox.dataset.togetherEvent}"]`
    );
    if (weight) {
      weight.disabled = !checkbox.checked;
    }
  });
});

document.addEventListener("click", (event) => {
  const dayToggle = event.target.closest("[data-attendance-day-toggle]");
  if (dayToggle) {
    const tbody = dayToggle.closest("[data-attendance-day]");
    tbody.classList.toggle("collapsed");
    dayToggle.setAttribute(
      "aria-expanded",
      String(!tbody.classList.contains("collapsed"))
    );
    return;
  }

  const expandSeries = event.target.closest("[data-event-series-expand]");
  if (expandSeries) {
    const series = expandSeries.closest("[data-event-series]");
    const children = series
      .querySelector(".event-picker-children");
    children.hidden = !children.hidden;
    series
      .querySelectorAll("[data-event-series-expand]")
      .forEach((control) => {
        control.setAttribute("aria-expanded", String(!children.hidden));
      });
    return;
  }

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
