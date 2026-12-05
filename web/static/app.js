document.addEventListener("change", (event) => {
  const toggle = event.target.closest("[data-separate-toggle]");
  if (toggle) {
    const form = toggle.closest("[data-family-form]");
    const count = form.querySelector("[data-member-count]");
    if (count) {
      count.hidden = toggle.checked;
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
