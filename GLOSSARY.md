# Wavelength glossary

**Wavelength.** A semantic publish/subscribe network. You subscribe to *meaning*, not keywords or sources. Items that are "on your wavelength" reach you, and you steer what that means.

**Event.** One piece of incoming information, such as an arXiv paper, a Hacker News post, a GitHub release or an RSS article. It is published once by a source and may be delivered to many subscriptions.

**Source.** Where events come from (arXiv, Hacker News, GitHub, an RSS feed).

**Subscription.** A standing interest owned by a user. It is written in natural language and refined by weighted Concepts. A user may hold several independent subscriptions.

**Concept.** A named idea defined by a few *contrasting* example texts: what it is versus what it is not, such as "practical implementation" vs "pure theory". A Concept can be shared and reused across subscriptions and users. Each Concept yields two directions:
- its **embedding direction**, which steers *which* events match;
- its **activation direction**, which steers *how* the Briefing is written.

**Weight.** How strongly a Concept pulls a subscription, set on the spider/radar control. A negative weight pushes the Concept away. It is not a logical NOT.

**Embedding steering.** Moving a subscription's meaning by adding weighted Concept embedding directions. It changes what matches. _Avoid:_ calling this "activation steering".

**Activation steering.** Changing a language model's internal activations while it generates text, by adding weighted Concept activation directions. In Wavelength it shapes the Briefing only, never matching.

**Match.** An event whose similarity to a subscription is at or above that subscription's threshold. Every subscriber above the bar is a match, not just the top few.

**Threshold.** The similarity bar a subscription uses to decide a match. It is visible to and adjustable by its owner.

**Delivery.** A match that has reached a subscription's feed. It is recorded once per (event, subscription), however many times the system retries.

**Explanation.** The record attached to a delivery of why it matched and how it travelled: the source, the per-Concept contributions, the score versus the threshold, and the route through the system with measured timings. Similarity explains closeness, not causal relevance.

**Briefing.** A short text written by a small language model that summarises a subscription's recent deliveries, steered live by the subscription's Concepts.

**Feed.** A subscription's deliveries in order. It is shown in the app and also published as an RSS/Atom URL.
