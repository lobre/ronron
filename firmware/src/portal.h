// Wi-Fi setup: the plush opens its own network "Ronron-XXXX" with a small
// page to pick the home network. Restarts once a network works.
#pragma once

namespace portal {

// Runs until a network is saved (then restarts) or 5 minutes pass.
void run();

}  // namespace portal
