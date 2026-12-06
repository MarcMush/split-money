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

  const attendanceAll = event.target.closest("[data-attendance-all]");
  if (attendanceAll) {
    document.querySelectorAll("[data-attendance-day]").forEach((day) => {
      setAttendanceDaySelected(day, attendanceAll.checked);
    });
    updateAttendanceAll();
    return;
  }

  const memberAll = event.target.closest("[data-attendance-member-all]");
  if (memberAll) {
    const personID = memberAll.dataset.attendanceMemberAll;
    document
      .querySelectorAll(`[data-person-event][data-person-id="${personID}"]`)
      .forEach((checkbox) => {
        checkbox.checked = memberAll.checked;
      });
    document.querySelectorAll("[data-attendance-day]").forEach(updateAttendanceDay);
    updateFamilyEventControls();
    updateAttendanceMemberControls();
    updateAttendanceAll();
    return;
  }

  const dayMember = event.target.closest("[data-attendance-day-member]");
  if (dayMember) {
    const personID = dayMember.dataset.attendanceDayMember;
    const day = dayMember.closest("[data-attendance-day]");
    day.querySelectorAll(
      `[data-person-event][data-person-id="${personID}"]`
    ).forEach((checkbox) => {
      checkbox.checked = dayMember.checked;
    });
    updateFamilyEventControls(day);
    updateAttendanceDay(day);
    updateAttendanceMemberControls();
    updateAttendanceAll();
    return;
  }

  const daySelect = event.target.closest("[data-attendance-day-select]");
  if (daySelect) {
    const day = daySelect.closest("[data-attendance-day]");
    setAttendanceDaySelected(day, daySelect.checked);
    updateFamilyEventControls(day);
    updateAttendanceDay(day);
    updateAttendanceMemberControls();
    updateAttendanceAll();
    return;
  }

  const familyEvent = event.target.closest("[data-family-event]");
  if (familyEvent) {
    const eventID = familyEvent.dataset.familyEvent;
    document.querySelectorAll(`[data-person-event="${eventID}"]`).forEach((personCheckbox) => {
      personCheckbox.checked = familyEvent.checked;
    });
    familyEvent.indeterminate = false;
    updateAttendanceDay(familyEvent.closest("[data-attendance-day]"));
    updateAttendanceMemberControls();
    updateAttendanceAll();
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
    updateAttendanceDay(personEvent.closest("[data-attendance-day]"));
    updateAttendanceMemberControls();
    updateAttendanceAll();
  }

  const togetherEvent = event.target.closest("[data-together-event]");
  if (togetherEvent) {
    const weight = document.querySelector(
      `[name="family_weight_${togetherEvent.dataset.togetherEvent}"]`
    );
    if (weight) {
      weight.disabled = !togetherEvent.checked;
    }
    updateAttendanceDay(togetherEvent.closest("[data-attendance-day]"));
    updateAttendanceAll();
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
  initializeAttendanceControls();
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

function setAttendanceDaySelected(day, selected) {
  day.querySelectorAll("[data-family-event], [data-person-event]").forEach((checkbox) => {
    checkbox.checked = selected;
  });
  day.querySelectorAll("[data-together-event]").forEach((checkbox) => {
    checkbox.checked = selected;
    const weight = day.querySelector(
      `[name="family_weight_${checkbox.dataset.togetherEvent}"]`
    );
    if (weight) weight.disabled = !selected;
  });
  const daySelect = day.querySelector("[data-attendance-day-select]");
  if (daySelect) {
    daySelect.checked = selected;
    daySelect.indeterminate = false;
  }
  updateAttendanceDay(day);
  updateAttendanceMemberControls();
}

function updateAttendanceDay(day) {
  if (!day) return;
  const eventIDs = new Set(
    Array.from(
      day.querySelectorAll("[data-family-event], [data-together-event]")
    ).map((control) => control.dataset.familyEvent || control.dataset.togetherEvent)
  );
  let selectedEvents = 0;
  let hasPartialEvent = false;
  eventIDs.forEach((eventID) => {
    const together = day.querySelector(`[data-together-event="${eventID}"]`);
    if (together) {
      selectedEvents += together.checked ? 1 : 0;
      return;
    }
    const family = day.querySelector(`[data-family-event="${eventID}"]`);
    selectedEvents += family?.checked && !family.indeterminate ? 1 : 0;
    hasPartialEvent = hasPartialEvent || Boolean(family?.indeterminate);
  });
  const daySelect = day.querySelector("[data-attendance-day-select]");
  if (!daySelect) return;
  daySelect.checked = eventIDs.size > 0 && selectedEvents === eventIDs.size;
  daySelect.indeterminate =
    hasPartialEvent || (selectedEvents > 0 && selectedEvents < eventIDs.size);
}

function updateAttendanceAll() {
  const all = document.querySelector("[data-attendance-all]");
  if (!all) return;
  const daySelects = Array.from(
    document.querySelectorAll("[data-attendance-day-select]")
  );
  const checked = daySelects.filter((checkbox) => checkbox.checked).length;
  all.checked = daySelects.length > 0 && checked === daySelects.length;
  all.indeterminate =
    (checked > 0 && checked < daySelects.length) ||
    daySelects.some((checkbox) => checkbox.indeterminate);
}

function updateFamilyEventControls(scope = document) {
  scope.querySelectorAll("[data-family-event]").forEach((family) => {
    const eventID = family.dataset.familyEvent;
    const members = Array.from(
      scope.querySelectorAll(`[data-person-event="${eventID}"]`)
    );
    const selected = members.filter((checkbox) => checkbox.checked).length;
    family.checked = members.length > 0 && selected === members.length;
    family.indeterminate = selected > 0 && selected < members.length;
  });
}

function updateAttendanceMemberControls() {
  document.querySelectorAll("[data-attendance-member-all]").forEach((all) => {
    const personID = all.dataset.attendanceMemberAll;
    const members = Array.from(
      document.querySelectorAll(
        `[data-person-event][data-person-id="${personID}"]`
      )
    );
    const selected = members.filter((checkbox) => checkbox.checked).length;
    all.checked = members.length > 0 && selected === members.length;
    all.indeterminate = selected > 0 && selected < members.length;
  });
  document.querySelectorAll("[data-attendance-day-member]").forEach((dayMember) => {
    const day = dayMember.closest("[data-attendance-day]");
    const personID = dayMember.dataset.attendanceDayMember;
    const members = Array.from(
      day.querySelectorAll(
        `[data-person-event][data-person-id="${personID}"]`
      )
    );
    const selected = members.filter((checkbox) => checkbox.checked).length;
    dayMember.checked = members.length > 0 && selected === members.length;
    dayMember.indeterminate = selected > 0 && selected < members.length;
  });
}

function initializeAttendanceControls() {
  document.querySelectorAll("[data-attendance-day]").forEach((day) => {
    updateFamilyEventControls(day);
    updateAttendanceDay(day);
  });
  updateAttendanceMemberControls();
  updateAttendanceAll();
}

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
