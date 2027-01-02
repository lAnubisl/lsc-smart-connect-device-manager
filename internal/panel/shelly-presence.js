// Shelly Presence Gen4. Install the personalized copy from /sensors.
let url = "http://MANAGER_ADDRESS/presence";
let token = "SENSOR_TOKEN";
let zone = "presencezone:200";
let busy = false;
let sent = null;
let due = 0;
let retryAt = 0;

function update() {
  if (busy) return;
  let state = Shelly.getComponentStatus(zone);
  if (!state || typeof state.value !== "boolean") return;
  let now = Shelly.getComponentStatus("sys").uptime;
  let value = state.value;
  if (now < retryAt || (value === sent && now < due)) return;

  busy = true;
  Shelly.call("HTTP.Request", {
    method: "POST",
    url: url,
    headers: {"Authorization": "Bearer " + token, "Content-Type": "application/json"},
    body: JSON.stringify({present: value}),
    timeout: 5
  }, function(result, error) {
    busy = false;
    if (error || !result || result.code !== 204) {
      sent = null;
      retryAt = Shelly.getComponentStatus("sys").uptime + 5;
      print("Presence delivery failed", error, result ? result.code : 0);
      return;
    }
    sent = value;
    due = now + (value ? 15 : 300);
  });
}

Shelly.addStatusHandler(function(event) {
  if (event.component === zone) update();
});
Timer.set(1000, true, update);
update();
