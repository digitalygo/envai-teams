local function stripAttributes(el)
    if el.attr ~= nil then
        el.attr = pandoc.Attr{}
    end
    if el.attributes ~= nil then
        el.attributes = pandoc.AttributeList{}
    end
    if el.identifier ~= nil then
        el.identifier = ""
    end
    if el.classes ~= nil then
        el.classes = pandoc.List{}
    end
    return el
end

function Inline(el)
    return stripAttributes(el)
end

function Block(el)
    return stripAttributes(el)
end

function Str(el)
    el.text = el.text:gsub("url%s*%(%s*['\"]?[^%)'\"]*['\"]?%)", "")
    el.text = el.text:gsub("@import", "")
    return el
end

function Link(el)
    return el.content
end

function Image(el)
    return {}
end

function RawInline(el)
    return {}
end

function RawBlock(el)
    return {}
end

function Cite(el)
    return {}
end

function Include(el)
    return {}
end

function Underline(el)
    return {}
end

function Meta(meta)
    return pandoc.Meta{}
end
