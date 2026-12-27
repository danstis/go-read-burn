const input = document.getElementById("inputText");
const counter = document.getElementById("input_count");

function updateCounter() {
  const used = input.value.length;
  const remaining = input.maxLength - used;
  counter.textContent = `${used} / ${input.maxLength} characters`;
  counter.classList.toggle("text-warning", remaining >= 0 && remaining < 100);
  counter.classList.toggle("text-danger", remaining < 0);
}

input.addEventListener("input", updateCounter);
updateCounter();
