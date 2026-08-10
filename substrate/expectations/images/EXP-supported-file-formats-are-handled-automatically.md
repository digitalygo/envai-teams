---
type: feature
priority: critical
area: images
---

# Supported file formats are handled automatically

## Purpose & Value

Clients expect supported file formats to work consistently across every relevant model without requiring them to understand or compensate for model-specific limitations. This keeps integrations dependable, removes manual conversion work, and ensures the product remains reliable from asset submission through final delivery.

## Expected Outcomes

### Primary outcome

When a user supplies or requests a format that belongs to the product-supported offering, the product treats that as the user-facing contract. If the selected model requires or emits a different native format, the product performs the necessary conversion internally while preserving the expected behavior for the user.

### Key behaviors

- **Automatic input normalization**: User-supplied files in any supported format are accepted and adapted internally when the selected model requires another supported format for processing.
- **Automatic output delivery**: Final downloadable assets are delivered in the supported format requested by the user, even when the selected model emits another native format.
- **Model limitations stay internal**: Users are not required to understand, select around, or compensate for model-specific file-format limitations.
- **Consistent format contract**: The delivered file and surfaced format information stay aligned with the effective format promised to the user.
- **Clear support boundary**: Only formats outside the product-supported offering may be rejected; native model limitations alone are not an acceptable reason to reject a supported request or miss the requested delivery format.

### User segments

- **API integrators**: Can automate downstream workflows assuming the delivered file matches the requested format.
- **Creative and content teams**: Can submit source assets and receive final files without manual conversion before or after generation.
- **Operations teams**: Avoid support churn caused by inconsistent file-type behavior across models.

## Success Criteria

- [ ] A supported input format is accepted consistently across all relevant models, even when the selected model requires another supported format internally.
- [ ] A supported requested output format is delivered consistently across all relevant models, even when the selected model emits another format natively.
- [ ] Users are not required to retry with another model or manually convert source files to start a supported request.
- [ ] Users are not required to manually convert delivered files to obtain a supported requested output format.
- [ ] The delivered binary file and exposed format metadata match the effective user-facing format.
- [ ] Equivalent requests routed through different model providers preserve the same supported-format behavior on both input and output.
- [ ] If a supplied or requested format is outside the product-supported set, the product communicates that clearly instead of failing ambiguously.

## Out of Scope

- Formats that are not part of the product-supported input or output offering.
- Content transformations that change the substance of the asset beyond the necessary file-format adaptation.
- Manual customer-side conversion workflows as a substitute for product behavior.
