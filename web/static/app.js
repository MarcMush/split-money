document.addEventListener("change", (event) => {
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

      document.addEventListener("click", (event) => {
        const addMember = event.target.closest("[data-add-member]");
        if (!addMember) {
          return;
        }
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
        if (!row.querySelector("[data-remove-member]")) {
          const removeButton = document.createElement("button");
          removeButton.type = "button";
          removeButton.className = "link danger";
          removeButton.dataset.removeMember = "";
          removeButton.textContent = roster.dataset.removeMemberLabel || "";
          row.appendChild(removeButton);
        }
        rows.appendChild(row);
      });

      document.addEventListener("click", (event) => {
        const removeMember = event.target.closest("[data-remove-member]");
        if (!removeMember) {
          return;
        }
        const row = removeMember.closest("[data-member-row]");
        if (row) {
          row.remove();
        }
      });
    }
  }

  const familyToggle = event.target.closest("[data-family-toggle]");
  if (familyToggle) {
    const details = familyToggle.closest("[data-family-participation]").querySelector("[data-family-details]");
    if (details) {
      details.hidden = !familyToggle.checked;
    }
  }
});
