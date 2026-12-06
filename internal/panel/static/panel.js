document.addEventListener('change', (event) => {
  const sunset = event.target;
  if (!sunset.matches('.schedule-editor [name="at_sunset"]')) return;

  const onTime = sunset.form.elements.on_time;
  if (sunset.checked) onTime.value = '';
  onTime.disabled = sunset.checked;
});

document.addEventListener('toggle', (event) => {
  const details = event.target;
  if (!details.matches('details.plug-info') || !details.open) return;

  details.querySelector('.info-content').dispatchEvent(new Event('plug-info-open'));
}, true);
